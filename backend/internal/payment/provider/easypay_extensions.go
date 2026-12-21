package provider

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/shopspring/decimal"
)

// Some gateways supply non-string legacy fields alongside payment_info. Ignore
// those fields, but revalidate every required field after a failed decode.
func parseEasyPayNonstandardResponse(body []byte, originalErr error) (*payment.CreatePaymentResponse, error) {
	var resp struct {
		Code        int             `json:"code"`
		Msg         string          `json:"msg"`
		TradeNo     string          `json:"trade_no"`
		PayURL      json.RawMessage `json:"payurl"`
		PaymentInfo json.RawMessage `json:"payment_info"`
	}
	err := json.Unmarshal(body, &resp)
	if len(resp.PaymentInfo) == 0 {
		return nil, fmt.Errorf("easypay parse: %w", originalErr)
	}
	if err != nil {
		return nil, fmt.Errorf("easypay parse: %w", err)
	}
	if resp.Code != easypayCodeSuccess {
		return nil, fmt.Errorf("easypay error: %s", resp.Msg)
	}
	var cashier string
	if err := json.Unmarshal(resp.PayURL, &cashier); err != nil {
		cashier = ""
	}
	return easyPayPaymentInfoResponse(resp.TradeNo, cashier, resp.PaymentInfo), nil
}

// Explicit null, malformed or expired info must never restore a legacy QR code.
func easyPayPaymentInfoResponse(tradeNo, cashier string, raw json.RawMessage) *payment.CreatePaymentResponse {
	info, cashier := payment.NormalizePaymentInfo(payment.ParsePaymentInfo(raw), cashier, time.Time{}, time.Now())
	return &payment.CreatePaymentResponse{TradeNo: tradeNo, PayURL: cashier, PaymentInfo: info}
}

// Keep the standard paid verdict. A top-level trade_status may mask a newer
// success in data; that explicit success takes precedence over a terminal state.
func easyPayExtendedQueryStatus(status string, top, data easyPayQueryData) (string, bool) {
	if status != payment.ProviderStatusPending {
		return status, false
	}
	if top.TradeStatus != nil && data.TradeStatus != nil && *data.TradeStatus == tradeStatusSuccess {
		return payment.ProviderStatusPaid, false
	}
	status = easyPayTerminalQueryStatus(top, data)
	return status, status == payment.ProviderStatusPending && easyPayPendingVerified(top, data)
}

// Pending is actionable only when every supplied state field agrees and at
// least one field positively identifies pending. Unknown/empty/conflicting
// answers retain the legacy Status but cannot release a recovery barrier.
func easyPayPendingVerified(sources ...easyPayQueryData) bool {
	confirmed := false
	for _, data := range sources {
		if data.TradeStatus != nil {
			switch *data.TradeStatus {
			case "WAITING", "WAIT_BUYER_PAY":
				confirmed = true
			default:
				return false
			}
		}
		if raw := pickEasyPayJSON(data.Status, nil); raw != nil {
			if easyPayJSONScalar(raw) != "0" {
				return false
			}
			confirmed = true
		}
		if raw := pickEasyPayJSON(data.OrderStatus, nil); raw != nil {
			if strings.ToLower(easyPayJSONScalar(raw)) != payment.ProviderStatusPending {
				return false
			}
			confirmed = true
		}
		if raw := pickEasyPayJSON(data.ExpireReason, nil); raw != nil {
			var reason string
			if json.Unmarshal(raw, &reason) != nil || strings.TrimSpace(reason) != "" {
				return false
			}
		}
	}
	return confirmed
}

// Only the explicit extension may close an unpaid order. Legacy status=0
// cannot distinguish pending, expired and cancelled. Conflicting or unknown
// fields stay pending; the existing paid precedence above remains authoritative.
func easyPayTerminalQueryStatus(sources ...easyPayQueryData) string {
	var orderStatus, expireReason string
	for _, data := range sources {
		if data.TradeStatus != nil {
			return payment.ProviderStatusPending
		}
		if raw := pickEasyPayJSON(data.Status, nil); raw != nil && easyPayJSONScalar(raw) != "0" {
			return payment.ProviderStatusPending
		}
		if raw := pickEasyPayJSON(data.OrderStatus, nil); raw != nil {
			value := strings.ToLower(easyPayJSONScalar(raw))
			if value != payment.ProviderStatusExpired && value != payment.ProviderStatusCancelled {
				return payment.ProviderStatusPending
			}
			if orderStatus != "" && orderStatus != value {
				return payment.ProviderStatusPending
			}
			orderStatus = value
		}
		if raw := pickEasyPayJSON(data.ExpireReason, nil); raw != nil {
			value := strings.ToLower(easyPayJSONScalar(raw))
			// Empty/null reasons accompany gateways that only expose order_status.
			if value == "" && string(raw) != `""` {
				return payment.ProviderStatusPending
			}
			if value != "" && value != "timeout" && value != payment.ProviderStatusCancelled {
				return payment.ProviderStatusPending
			}
			if expireReason != "" && value != "" && expireReason != value {
				return payment.ProviderStatusPending
			}
			if value != "" {
				expireReason = value
			}
		}
	}
	switch orderStatus {
	case payment.ProviderStatusExpired:
		if expireReason == payment.ProviderStatusCancelled {
			return payment.ProviderStatusCancelled
		}
		return payment.ProviderStatusExpired
	case payment.ProviderStatusCancelled:
		if expireReason != "timeout" {
			return payment.ProviderStatusCancelled
		}
	}
	return payment.ProviderStatusPending
}

// These fields are set exclusively by the merchant-authenticated query. A
// signed callback still carries the protocol's original money value.
func (e *EasyPay) querySettlementMetadata(result *easyPayQueryResult) map[string]string {
	metadata := e.MerchantIdentityMetadata()
	metadata["easypay_query_order"] = result.orderID
	metadata["easypay_query_money"] = result.originalMoney
	metadata["easypay_query_trade"] = result.explicitTradeNo
	if result.extended {
		metadata["easypay_actual_extension"] = "true"
	}
	if result.unpaidVerified {
		metadata["easypay_unpaid_confirmed"] = "true"
	}
	if result.status == payment.ProviderStatusPaid {
		metadata["easypay_order_confirmed"] = "true"
		metadata["actual_money"] = result.actualMoney
	}
	return metadata
}

var easyPaySettlementMoneyPattern = regexp.MustCompile("^(0|[1-9][0-9]{0,11})([.][0-9]{1,2})?$")

func canonicalEasyPaySettlementMoney(value string) string {
	if !easyPaySettlementMoneyPattern.MatchString(value) {
		return "invalid"
	}
	amount, err := decimal.NewFromString(value)
	if err != nil || !amount.IsPositive() {
		return "invalid"
	}
	return amount.StringFixed(2)
}

type easyPaySettlementEvidence struct {
	original, actual, trade           string
	extended, hasPID, hasOrder, valid bool
}

// Optional identity and money fields may be absent on legacy gateways. Once
// present, every value must agree, including when no actual_money was returned.
func (e *EasyPay) querySettlementEvidence(orderID string, paid bool, sources ...easyPayQueryData) easyPaySettlementEvidence {
	evidence := easyPaySettlementEvidence{valid: true}
	for _, source := range sources {
		if len(source.ActualMoney) != 0 || len(source.OrderStatus) != 0 || len(source.ExpireReason) != 0 || len(source.ExpiresAt) != 0 {
			evidence.extended = true
		}
		if len(source.PID) != 0 {
			evidence.hasPID = true
			evidence.valid = evidence.valid && easyPayJSONScalar(source.PID) == e.config["pid"]
		}
		if len(source.OutTradeNo) != 0 {
			evidence.hasOrder = true
			evidence.valid = evidence.valid && easyPayJSONScalar(source.OutTradeNo) == orderID
		}
		if len(source.TradeNo) != 0 {
			value := easyPayJSONScalar(source.TradeNo)
			// Some ordinary pending queries have not yet assigned a trade number.
			// An empty or null trade is absent; malformed structured values are not.
			if value == "" && string(source.TradeNo) != "null" {
				var emptyTrade string
				evidence.valid = evidence.valid && json.Unmarshal(source.TradeNo, &emptyTrade) == nil
			}
			if paid || value != "" {
				evidence.valid = evidence.valid && value != "" && (evidence.trade == "" || evidence.trade == value)
				evidence.trade = value
			}
		}
		if paid {
			if len(source.ExpireReason) != 0 && string(source.ExpireReason) != "null" {
				var reason string
				evidence.valid = evidence.valid && json.Unmarshal(source.ExpireReason, &reason) == nil && strings.TrimSpace(reason) == ""
			}
			evidence.valid = evidence.valid &&
				(source.TradeStatus == nil || *source.TradeStatus == tradeStatusSuccess) &&
				(len(source.Status) == 0 || easyPayJSONScalar(source.Status) == "1") &&
				(len(source.OrderStatus) == 0 || easyPayJSONScalar(source.OrderStatus) == "paid")
		}
		for _, field := range []struct {
			raw json.RawMessage
			dst *string
		}{{source.Money, &evidence.original}, {source.ActualMoney, &evidence.actual}} {
			if len(field.raw) == 0 || (!paid && string(field.raw) == "null") {
				continue
			}
			value := canonicalEasyPaySettlementMoney(easyPayJSONScalar(field.raw))
			evidence.valid = evidence.valid && value != "invalid" && (*field.dst == "" || *field.dst == value)
			*field.dst = value
		}
	}
	if paid && (evidence.original == "" || (evidence.extended && (!evidence.hasPID || !evidence.hasOrder || evidence.trade == "" || evidence.actual == ""))) {
		evidence.valid = false
	}
	if !evidence.valid {
		evidence.actual = "invalid"
	}
	return evidence
}

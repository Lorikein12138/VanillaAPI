package provider

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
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

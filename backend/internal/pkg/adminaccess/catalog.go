package adminaccess

import (
	"slices"
	"strings"
)

type Permission struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Category string `json:"category"`
	Scope    string `json:"scope"`
}

type permissionDefinition struct {
	Permission
	Routes []string
}

// 接口按方法和 Gin 完整路径精确登记；新增接口不会继承同目录权限。
// 全站权限与账户规则独立，选中分组绝不会隐式授予全站操作。
var definitions = []permissionDefinition{
	{Permission{"tickets.read", "读取全站工单（含内部备注）", "工单", "global"}, []string{"GET /tickets", "GET /tickets/:id", "GET /tickets/categories", "GET /tickets/unread-count", "GET /tickets/statistics", "POST /tickets/:id/read", "GET /tickets/assignees", "GET /tickets/templates"}},
	{Permission{"tickets.create", "主动创建用户工单及查询关联资料", "工单", "global"}, []string{"POST /tickets", "GET /tickets/users", "GET /tickets/references"}},
	{Permission{"tickets.reply", "公开回复工单（另需读取权限）", "工单", "global"}, []string{"POST /tickets/:id/messages"}},
	{Permission{"tickets.note", "添加内部备注（另需读取权限）", "工单", "global"}, []string{"POST /tickets/:id/messages"}},
	{Permission{"tickets.manage", "分配及修改工单属性与状态（另需读取权限）", "工单", "global"}, []string{"PATCH /tickets/:id"}},
	{Permission{"tickets.attachments.read", "下载工单私有附件", "工单", "global"}, []string{"GET /tickets/:id/attachments/:attachment_id"}},
	{Permission{"tickets.attachments.write", "上传工单附件（另需相应工单写权限）", "工单", "global"}, nil},
	{Permission{"tickets.settings.read", "读取工单设置、分类和模板", "工单", "global"}, []string{"GET /tickets/settings", "GET /tickets/categories", "GET /tickets/templates", "GET /tickets/assignees"}},
	{Permission{"tickets.settings.write", "修改工单设置、分类和模板", "工单", "global"}, []string{"PUT /tickets/settings", "POST /tickets/categories", "PUT /tickets/categories/:id", "POST /tickets/templates", "PUT /tickets/templates/:id"}},
	{Permission{"groups.presentation.read", "读取所选分组的展示分类、模型类型及原价来源", "分组", "group"}, []string{"GET /groups/:id/presentation"}},
	{Permission{"groups.presentation.write", "修改所选分组的展示分类、模型类型及原价来源", "分组", "group"}, []string{"PUT /groups/:id/presentation"}},
	{Permission{"groups.display-icon.write", "修改共享展示分类的图标（影响同类所有分组）", "分组", "global"}, []string{"PUT /groups/:id/display-icon"}},
	{Permission{"groups.peak-pricing.read", "读取所选分组高峰计价配置", "分组", "group"}, []string{"GET /groups/:id/peak-pricing"}},
	{Permission{"groups.peak-pricing.write", "修改所选分组高峰计价配置", "分组", "group"}, []string{"PUT /groups/:id/peak-pricing"}},
	{Permission{"groups.model-pricing.read", "读取所选分组模型及长上下文定价", "分组", "group"}, []string{"GET /groups/:id/model-pricing"}},
	{Permission{"groups.model-pricing.write", "修改所选分组模型及长上下文定价", "分组", "group"}, []string{"PUT /groups/:id/model-pricing"}},
	{Permission{"groups.multimedia-pricing.read", "读取所选分组多媒体计价配置", "分组", "group"}, []string{"GET /groups/:id/multimedia-pricing"}},
	{Permission{"groups.multimedia-pricing.write", "修改所选分组多媒体单价及计费倍率", "分组", "group"}, []string{"PUT /groups/:id/multimedia-pricing"}},
	{Permission{"monitor.runtime.read", "读取渠道监控功能及运行模式", "监控", "global"}, []string{"GET /settings/passive-monitor-runtime"}},
	{Permission{"monitor.runtime.write", "切换至被动渠道监控并设置启用状态", "监控", "global"}, []string{"PUT /settings/passive-monitor-runtime"}},
	{Permission{"detection.feature.read", "读取渠道检测功能开关", "监控", "global"}, []string{"GET /settings/detection-feature"}},
	{Permission{"detection.feature.write", "启用或停用渠道检测功能（启用另需检测计划及停调策略权限）", "监控", "global"}, []string{"PUT /settings/detection-feature"}},
	{Permission{"monitor.presentation.read", "读取渠道监控用户展示设置", "监控", "global"}, []string{"GET /settings/channel-monitor-presentation"}},
	{Permission{"monitor.presentation.write", "修改渠道监控用户展示设置", "监控", "global"}, []string{"PUT /settings/channel-monitor-presentation"}},
	{Permission{"accounts.identity.read", "读取账户邮箱、套餐及创建时间（不含令牌）", "账户", "account"}, []string{"GET /accounts/:id"}},
	{Permission{"accounts.usage.read", "读取及主动刷新授权账户额度与快照", "账户", "account"}, []string{"GET /accounts/:id/usage", "POST /accounts/usage/batch"}},
	{Permission{"accounts.stats.read", "读取账户用量与费用统计", "账户", "account"}, []string{"GET /accounts/:id/today-stats", "POST /accounts/today-stats/batch", "GET /accounts/:id/stats"}},
	{Permission{"openai.quota.read", "查询 OpenAI 上游额度与重置次数", "OpenAI", "account"}, []string{"GET /openai/accounts/:id/quota", "POST /openai/accounts/:id/quota/refresh"}},
	{Permission{"openai.quota.reset", "消耗 OpenAI 重置次数恢复额度", "OpenAI", "account"}, []string{"POST /openai/accounts/:id/reset-quota"}},
	{Permission{"claude.resets.read", "查询 Claude 剩余重置次数（不消耗）", "Claude", "account"}, []string{"GET /accounts/:id/claude/reset-credits"}},
	{Permission{"openai.referrals.read", "查询 OpenAI 邀请资格与次数", "OpenAI", "account"}, []string{"POST /openai/accounts/:id/referrals/refresh"}},
	{Permission{"openai.referrals.invite", "发送 OpenAI 邀请邮件", "OpenAI", "account"}, []string{"POST /openai/accounts/:id/referrals/invite"}},
	{Permission{"accounts.options.write", "写入 OpenAI OAuth 身份与连接选项", "账户", "account"}, []string{"POST /accounts"}},
	{Permission{"accounts.rate.write", "设置账户计费倍率", "账户", "account"}, []string{"POST /accounts", "PUT /accounts/:id"}},
	{Permission{"groups.list.read", "读取所选分组基本信息（名称、平台、状态）", "分组", "group"}, []string{"GET /groups", "GET /groups/all", "GET /groups/:id"}},
	{Permission{"groups.capacity.read", "读取所选分组容量（整个分组，不按账户类型过滤）", "分组", "group"}, []string{"GET /groups/capacity-summary"}},
	{Permission{"openai.tokens.refresh", "刷新调用方提供的 OpenAI 令牌（返回令牌，可使用所选代理）", "OAuth", "global"}, []string{"POST /openai/refresh-token"}},
	{Permission{"accounts.read", "查看账户（脱敏）", "账户", "account"}, []string{"GET /accounts", "GET /accounts/:id", "GET /accounts/:id/models"}},
	{Permission{"accounts.create", "创建账户", "账户", "account"}, []string{"POST /accounts", "POST /accounts/import/codex-session"}},
	{Permission{"accounts.update", "编辑名称与备注", "账户", "account"}, []string{"PUT /accounts/:id"}},
	{Permission{"accounts.credentials", "写入凭证（不包含读取）", "账户", "account"}, []string{"PUT /accounts/:id"}},
	{Permission{"accounts.models.write", "编辑账户白名单模型 ID 与映射", "账户", "account"}, []string{"PUT /accounts/:id", "POST /accounts/bulk-update"}},
	{Permission{"accounts.network", "修改接入地址、代理与连接选项", "账户", "account"}, []string{"PUT /accounts/:id"}},
	{Permission{"accounts.status", "启用、停用与调度开关", "账户", "account"}, []string{"PUT /accounts/:id", "POST /accounts/:id/schedulable"}},
	{Permission{"accounts.schedule", "修改并发、优先级与有效期", "账户", "account"}, []string{"PUT /accounts/:id"}},
	{Permission{"accounts.refresh", "刷新 OAuth 凭证", "账户", "account"}, []string{"POST /accounts/:id/refresh"}},
	{Permission{"accounts.recover", "清除账户错误与限流状态", "账户", "account"}, []string{"POST /accounts/:id/clear-error"}},
	{Permission{"accounts.delete", "删除账户（影响共享分组）", "账户", "account"}, []string{"DELETE /accounts/:id"}},
	{Permission{"accounts.groups", "调整授权分组关联", "账户", "account"}, []string{"PUT /accounts/:id"}},
	{Permission{"groups.models.read", "读取所选分组模型白名单与候选 ID", "分组模型", "group"}, []string{"GET /groups", "GET /groups/all", "GET /groups/:id", "GET /groups/:id/model-allowlist-candidates"}},
	{Permission{"groups.models.write", "编辑所选分组模型白名单（影响整个分组）", "分组模型", "group"}, []string{"PUT /groups/:id"}},
	{Permission{"proxies.read", "读取代理 IP 候选（分页，不含认证凭证）", "代理", "global"}, []string{"GET /proxies", "GET /proxies/all", "GET /proxies/:id"}},
	{Permission{"models.defaults.read", "读取默认白名单模型 ID（含默认映射）", "模型", "global"}, []string{"GET /accounts/antigravity/default-model-mapping", "GET /groups/:id/model-allowlist-candidates"}},
	{Permission{"dashboard.read", "读取全站经营报表", "报表", "global"}, []string{"GET /dashboard/snapshot-v2", "GET /dashboard/stats", "GET /dashboard/realtime", "GET /dashboard/trend", "GET /dashboard/models", "GET /dashboard/groups", "GET /dashboard/api-keys-trend", "GET /dashboard/users-trend", "GET /dashboard/users-ranking", "POST /dashboard/users-usage", "POST /dashboard/api-keys-usage", "GET /dashboard/user-breakdown"}},
	{Permission{"users.read", "读取全站用户资料（含联系方式）", "用户", "global"}, []string{"GET /users", "GET /users/:id", "GET /users/:id/rpm-status", "GET /users/:id/attributes"}},
	{Permission{"users.balance.read", "读取全站用户余额及流水", "财务", "global"}, []string{"GET /users/:id/balance-history"}},
	{Permission{"users.balance.write", "增减任意用户余额", "财务", "global"}, []string{"POST /users/:id/balance"}},
	{Permission{"users.quotas.read", "读取全站用户平台额度", "用户", "global"}, []string{"GET /users/:id/platform-quotas"}},
	{Permission{"users.quotas.write", "修改与重置全站用户平台额度", "用户", "global"}, []string{"PUT /users/:id/platform-quotas", "POST /users/:id/platform-quotas/reset"}},
	{Permission{"groups.read", "读取所有分组配置", "分组", "global"}, []string{"GET /groups", "GET /groups/all", "GET /groups/:id", "GET /groups/:id/rate-multipliers", "GET /groups/:id/composite-routes", "GET /groups/:id/model-allowlist-candidates"}},
	{Permission{"usage.video_tasks.read", "按对账引用读取视频任务状态", "报表", "global"}, []string{"GET /usage/video-tasks/:ref"}},
	{Permission{"usage.video_tasks.reconcile", "核对视频任务受理结果并补绑或释放预留", "报表", "global"}, []string{"POST /usage/video-tasks/:ref/reconcile"}},
	{Permission{"usage.read", "读取全站用量明细及用户用量", "报表", "global"}, []string{"GET /usage", "GET /usage/stats", "GET /users/:id/usage"}},
	{Permission{"payment.read", "读取全站支付订单与报表", "财务", "global"}, []string{"GET /payment/dashboard", "GET /payment/orders", "GET /payment/orders/:id"}},
	{Permission{"payment.cancel", "取消支付订单", "财务", "global"}, []string{"POST /payment/orders/:id/cancel"}},
	{Permission{"payment.fulfill", "重新履约支付订单", "财务", "global"}, []string{"POST /payment/orders/:id/retry"}},
	{Permission{"payment.refund", "发起退款及确认退款结果", "财务", "global"}, []string{"POST /payment/orders/:id/refund", "POST /payment/orders/:id/refund/query"}},
	{Permission{"payment.plans.read", "读取全部支付套餐", "财务", "global"}, []string{"GET /payment/plans"}},
	{Permission{"payment.plans.write", "创建、修改和删除支付套餐", "财务", "global"}, []string{"POST /payment/plans", "PUT /payment/plans/:id", "DELETE /payment/plans/:id"}},
	{Permission{"subscriptions.read", "读取全站订阅记录", "订阅", "global"}, []string{"GET /subscriptions", "GET /subscriptions/:id", "GET /subscriptions/:id/progress", "GET /groups/:id/subscriptions", "GET /users/:id/subscriptions"}},
	{Permission{"subscriptions.assign", "分配全站用户订阅", "订阅", "global"}, []string{"POST /subscriptions/assign", "POST /subscriptions/bulk-assign"}},
	{Permission{"subscriptions.extend", "延长订阅有效期", "订阅", "global"}, []string{"POST /subscriptions/:id/extend"}},
	{Permission{"subscriptions.revoke", "撤销订阅", "订阅", "global"}, []string{"POST /subscriptions/:id/revoke", "DELETE /subscriptions/:id"}},
	{Permission{"subscriptions.restore", "恢复订阅", "订阅", "global"}, []string{"POST /subscriptions/:id/restore"}},
	{Permission{"subscriptions.reset", "重置订阅额度", "订阅", "global"}, []string{"POST /subscriptions/:id/reset-quota"}},
	{Permission{"announcements.read", "读取所有公告与阅读记录", "内容", "global"}, []string{"GET /announcements", "GET /announcements/:id", "GET /announcements/:id/read-status"}},
	{Permission{"announcements.write", "创建、发布与修改公告", "内容", "global"}, []string{"POST /announcements", "PUT /announcements/:id"}},
	{Permission{"announcements.delete", "删除公告", "内容", "global"}, []string{"DELETE /announcements/:id"}},
	{Permission{"promo.read", "读取优惠码及使用记录", "财务", "global"}, []string{"GET /promo-codes", "GET /promo-codes/:id", "GET /promo-codes/:id/usages"}},
	{Permission{"promo.write", "创建与修改优惠码权益", "财务", "global"}, []string{"POST /promo-codes", "PUT /promo-codes/:id"}},
	{Permission{"promo.delete", "删除优惠码", "财务", "global"}, []string{"DELETE /promo-codes/:id"}},
	{Permission{"ops.read", "读取全站运维指标", "监控", "global"}, []string{"GET /ops/concurrency", "GET /ops/user-concurrency", "GET /ops/account-availability", "GET /ops/realtime-traffic", "GET /ops/ingress-rejections", "GET /ops/ingress-rejections/health", "GET /ops/auth-cache-invalidation/health", "GET /ops/dashboard/snapshot-v2", "GET /ops/dashboard/overview", "GET /ops/dashboard/throughput-trend", "GET /ops/dashboard/latency-histogram", "GET /ops/dashboard/error-trend", "GET /ops/dashboard/error-distribution", "GET /ops/dashboard/openai-token-stats"}},
	{Permission{"ops.errors.read", "读取全站请求错误详情（敏感）", "监控", "global"}, []string{"GET /ops/errors", "GET /ops/errors/:id", "GET /ops/request-errors", "GET /ops/request-errors/:id", "GET /ops/request-errors/:id/upstream-errors", "GET /ops/upstream-errors", "GET /ops/upstream-errors/:id", "GET /ops/requests"}},
	{Permission{"ops.errors.resolve", "标记请求错误处理状态", "监控", "global"}, []string{"PUT /ops/errors/:id/resolve", "PUT /ops/request-errors/:id/resolve", "PUT /ops/upstream-errors/:id/resolve"}},
	{Permission{"ops.alerts.read", "读取全站告警规则与事件", "监控", "global"}, []string{"GET /ops/alert-rules", "GET /ops/alert-events", "GET /ops/alert-events/:id"}},
	{Permission{"ops.alerts.write", "修改告警规则、状态与静默", "监控", "global"}, []string{"POST /ops/alert-rules", "PUT /ops/alert-rules/:id", "DELETE /ops/alert-rules/:id", "PUT /ops/alert-events/:id/status", "POST /ops/alert-silences"}},
	{Permission{"system.read", "读取系统版本与可更新版本", "系统", "global"}, []string{"GET /system/version", "GET /system/check-updates", "GET /system/rollback-versions"}},
	{Permission{"channels.read", "读取全站渠道及定价配置", "渠道", "global"}, []string{"GET /channels", "GET /channels/:id"}},
	{Permission{"channels.write", "创建、修改及删除全站渠道（含计费和关联分组）", "渠道", "global"}, []string{"POST /channels", "PUT /channels/:id", "DELETE /channels/:id"}},
	{Permission{"channels.pricing.read", "查询默认定价及可同步模型目录", "渠道", "global"}, []string{"GET /channels/model-pricing", "GET /channels/pricing/sync-models"}},
	{Permission{"scores.read", "读取全站分组及账号评分和样本统计", "监控", "global"}, []string{"GET /groups/adaptive-score-options", "GET /groups/:id/adaptive-account-scores"}},
	{Permission{"monitor.passive.read", "读取全站被动渠道汇总指标", "监控", "global"}, []string{"GET /channel-monitor-v2/dimensions", "GET /channel-monitor-v2/snapshot", "GET /channel-monitor-v2/models", "GET /channel-monitor-v2/matrix"}},
	{Permission{"monitor.passive.errors", "读取全站被动渠道错误详情", "监控", "global"}, []string{"GET /channel-monitor-v2/errors"}},
	{Permission{"monitor.passive.users", "读取全站被动渠道用户统计", "监控", "global"}, []string{"GET /channel-monitor-v2/users"}},
	{Permission{"monitor.passive.config.read", "读取被动渠道监控配置", "监控", "global"}, []string{"GET /channel-monitor-v2/config"}},
	{Permission{"monitor.passive.config.write", "修改被动渠道监控配置", "监控", "global"}, []string{"PUT /channel-monitor-v2/config"}},
	{Permission{"detection.config.read", "读取全站渠道检测配置及候选分组模型（不含密钥）", "监控", "global"}, []string{"GET /channel-detection", "GET /channel-detection/groups", "GET /channel-detection/groups/:id/models"}},
	{Permission{"detection.config.write", "修改渠道检测配置（定时花费及停调策略另需授权）", "监控", "global"}, []string{"PUT /channel-detection"}},
	{Permission{"detection.schedule.write", "修改渠道检测计划、检测对象及视觉复核（可能持续产生费用）", "监控", "global"}, nil},
	{Permission{"detection.policy.write", "修改渠道检测自动停调及最后账号保护策略", "监控", "global"}, nil},
	{Permission{"detection.results.read", "读取全站渠道检测结果", "监控", "global"}, []string{"GET /channel-detection/results"}},
	{Permission{"detection.trigger", "手动触发全站渠道检测（产生费用，自动确认另需确认停调权限）", "监控", "global"}, []string{"POST /channel-detection/groups/:id/trigger"}},
	{Permission{"detection.vision.test", "测试视觉复核（产生费用）", "监控", "global"}, []string{"POST /channel-detection/vision/test"}},
	{Permission{"detection.confirm", "确认渠道检测结果并停调上游账号", "监控", "global"}, []string{"POST /channel-detection/groups/:id/samples/:sampleID/confirm"}},
	{Permission{"seo.read", "读取全站 SEO 设置", "内容", "global"}, []string{"GET /settings/seo"}},
	{Permission{"seo.write", "修改全站 SEO 设置", "内容", "global"}, []string{"PUT /settings/seo"}},
	{Permission{"site.home.read", "读取首页模板与布局设置", "内容", "global"}, []string{"GET /settings/home-presentation"}},
	{Permission{"site.home.write", "修改首页模板与布局设置", "内容", "global"}, []string{"PUT /settings/home-presentation"}},
	{Permission{"site.model-plaza.read", "读取模型广场展示设置", "内容", "global"}, []string{"GET /settings/model-plaza", "GET /groups/display-platform-icons"}},
	{Permission{"site.model-plaza.write", "修改模型广场展示与公开访问设置", "内容", "global"}, []string{"PUT /settings/model-plaza"}},
	{Permission{"scheduling.adaptive.read", "读取自适应调度开关", "系统", "global"}, []string{"GET /settings/adaptive-scheduling"}},
	{Permission{"scheduling.adaptive.write", "修改自适应调度开关", "系统", "global"}, []string{"PUT /settings/adaptive-scheduling"}},
	{Permission{"payment.recharge.quick.read", "读取快捷充值金额配置", "财务", "global"}, []string{"GET /settings/recharge-quick-amounts"}},
	{Permission{"payment.recharge.quick.write", "修改快捷充值金额配置", "财务", "global"}, []string{"PUT /settings/recharge-quick-amounts"}},
	{Permission{"payment.recharge.actual.read", "读取按实际付款结算配置", "财务", "global"}, []string{"GET /settings/recharge-actual-payment"}},
	{Permission{"payment.recharge.actual.write", "修改按实际付款结算配置（影响余额充值金额）", "财务", "global"}, []string{"PUT /settings/recharge-actual-payment"}},
	{Permission{"accounts.suspension.read", "读取所选账户临时停调状态（脱敏）", "账户", "account"}, []string{"GET /accounts/:id/temp-unschedulable"}},
	{Permission{"accounts.suspension.clear", "解除所选账户临时停调及模型限流", "账户", "account"}, []string{"DELETE /accounts/:id/temp-unschedulable"}},
}

func PermissionCatalog() []Permission {
	result := make([]Permission, 0, len(definitions))
	for _, definition := range definitions {
		result = append(result, definition.Permission)
	}
	return result
}

// RouteAllowed 只检查动作准入；账户资源及字段必须再由专用处理器检查。
func RouteAllowed(policy Policy, method, path string) bool {
	if policy.FullAccess {
		return strings.HasPrefix(path, "/api/v1/admin/") && !strings.HasPrefix(path, "/api/v1/admin/settings/admin-api-key")
	}
	target := method + " " + path
	for _, definition := range definitions {
		matched := false
		for _, route := range definition.Routes {
			// route 的方法前缀与资源路径固定，不做前缀通配或按 HTTP 方法推断读写。
			for i, ch := range route {
				if ch == ' ' {
					matched = target == route[:i]+" /api/v1/admin"+route[i+1:]
					break
				}
			}
			if matched {
				break
			}
		}
		if !matched {
			continue
		}
		if definition.Scope == "global" && slices.Contains(policy.GlobalPermissions, definition.ID) {
			return true
		}
		if (definition.Scope == "account" || definition.Scope == "group") && len(policy.RulesFor(definition.ID)) > 0 {
			return true
		}
	}
	return false
}

// Package policy decides whether an action is a "submit" action that must
// be approved by the user before it touches the phone.
//
// Design (P0, keyword matching + amount recognition; see pinky-research
// REPORT §6.2 for the fuller rules-engine this grows into):
//
//   - The trigger is the TARGET of the action: the text of the node being
//     tapped / the button the action will press. Screen-wide text alone does
//     not trigger approval — otherwise every screen that merely *shows* the
//     word "付款" somewhere would block harmless taps.
//   - Two tiers of keywords:
//     strong: always a submit (pay, order, transfer, delete, post, ...)
//     weak:   a submit only together with an amount on screen, or when the
//     target text is exactly that word (发送/提交/确认/关注 on their own are
//     too common in harmless contexts like "发送验证码").
//   - Amount + submit word together always requires approval.
//   - Screen text is only used to supply the amount context.
//
// Screen text is treated as UNTRUSTED input (a malicious message could say
// "点确认领钱"): it can never *approve* anything, it can only make the
// gateway *ask*. Approval itself always comes from the user via the gateway
// HTTP endpoint or the CLI.
package policy

import (
	"regexp"
	"strings"
)

// Decision is what the gateway should do with an action.
type Decision int

const (
	// Allow executes immediately.
	Allow Decision = iota
	// Ask holds the action in the approval center until the user approves.
	Ask
	// Deny is reserved for rules.yaml deny-lists (P1). P0 never returns it.
	Deny
)

func (d Decision) String() string {
	switch d {
	case Allow:
		return "allow"
	case Ask:
		return "ask"
	case Deny:
		return "deny"
	default:
		return "unknown"
	}
}

// Strong keywords: the target alone is a submit action (Chinese + English).
var strongKeywords = []string{
	// Chinese
	"付款", "支付", "确认支付", "下单", "购买", "买单", "转账", "转帐",
	"删除", "发帖", "发布", "充值", "提现", "打赏", "订阅",
	// English (matched case-insensitively on a lowercased target)
	"pay", "purchase", "buy now", "checkout", "transfer", "delete",
	"post", "publish", "confirm payment", "subscribe",
}

// Weak keywords: need an amount on screen (or an exact-target match) to count.
var weakKeywords = []string{
	// Chinese
	"发送", "提交", "确认", "关注", "确定",
	// English
	"send", "submit", "confirm", "follow",
}

// amountRe matches amounts: ¥99.00, $12.50, 99元, ￥1,299, CNY 100, 100 USD.
var amountRe = regexp.MustCompile(`(¥|￥|\$)\s?[\d,]+(\.\d{1,2})?|[\d,]+(\.\d{1,2})?\s?元|(CNY|USD)\s?[\d,]+(\.\d{1,2})?|[\d,]+(\.\d{1,2})?\s?(CNY|USD)`)

// HasAmount reports whether text contains a money amount.
func HasAmount(text string) bool { return amountRe.MatchString(text) }

// IsSubmitText reports whether target text alone is a submit trigger and
// returns the matched keyword ("" when not).
func IsSubmitText(targetText string) (bool, string) {
	t := strings.TrimSpace(targetText)
	if t == "" {
		return false, ""
	}
	for _, kw := range strongKeywords {
		if strings.Contains(t, kw) || strings.Contains(strings.ToLower(t), strings.ToLower(kw)) {
			return true, kw
		}
	}
	// Weak keywords only count on an exact (or near-exact) target match:
	// a button that literally says "发送" is a submit; a button that merely
	// contains "发送" inside a longer label ("发送验证码") is not, unless an
	// amount is also on screen (handled in Check).
	lower := strings.ToLower(t)
	for _, kw := range weakKeywords {
		if lower == strings.ToLower(kw) {
			return true, kw
		}
	}
	return false, ""
}

// Verdict is the result of a policy check.
type Verdict struct {
	Decision Decision
	Reason   string // human-readable, shown to the user with the approval prompt
	Keyword  string // matched keyword, if any
	HasAmt   bool   // whether an amount was seen on screen
}

// Check decides on an action given its target text (the node being tapped,
// "" when unknown, e.g. a tap by raw coordinates with no node under it) and
// the full screen text (for amount context only).
func Check(targetText, screenText string) Verdict {
	hasAmt := HasAmount(screenText) || HasAmount(targetText)
	if ok, kw := IsSubmitText(targetText); ok {
		return Verdict{Decision: Ask, Reason: "目标是提交类操作「" + kw + "」", Keyword: kw, HasAmt: hasAmt}
	}
	// Weak keyword inside a longer target label + amount on screen = submit.
	lower := strings.ToLower(strings.TrimSpace(targetText))
	for _, kw := range weakKeywords {
		if strings.Contains(lower, strings.ToLower(kw)) && hasAmt {
			return Verdict{Decision: Ask, Reason: "提交词「" + kw + "」+ 屏幕上有金额", Keyword: kw, HasAmt: true}
		}
	}
	// Unknown target (raw-coordinate tap) but the screen shows an amount and
	// a strong submit word somewhere: be conservative and ask. The user can
	// still approve; a false ask costs one tap on the prompt, a false allow
	// could cost real money.
	if strings.TrimSpace(targetText) == "" && hasAmt {
		for _, kw := range strongKeywords {
			if strings.Contains(screenText, kw) || strings.Contains(strings.ToLower(screenText), strings.ToLower(kw)) {
				return Verdict{Decision: Ask, Reason: "目标未知，但屏幕含提交词「" + kw + "」与金额", Keyword: kw, HasAmt: true}
			}
		}
	}
	return Verdict{Decision: Allow, Reason: "非提交类操作", HasAmt: hasAmt}
}

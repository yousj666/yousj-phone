package policy

import "testing"

func TestStrongKeywordsAsk(t *testing.T) {
	cases := []struct{ target, screen string }{
		{"付款 ¥99.00", ""},
		{"确认支付", "订单"},
		{"下单", ""},
		{"删除", "相册"},
		{"转账", ""},
		{"发帖", ""},
		{"Pay Now", ""},
		{"Delete", ""},
		{"Checkout", "cart"},
	}
	for _, c := range cases {
		v := Check(c.target, c.screen)
		if v.Decision != Ask {
			t.Errorf("Check(%q): want Ask, got %v (%s)", c.target, v.Decision, v.Reason)
		}
	}
}

func TestWeakKeywordExactTargetAsks(t *testing.T) {
	for _, target := range []string{"发送", "提交", "确认", "关注", "Send", "Confirm"} {
		if v := Check(target, ""); v.Decision != Ask {
			t.Errorf("Check(%q): want Ask, got %v", target, v.Decision)
		}
	}
}

func TestWeakKeywordPlusAmountAsks(t *testing.T) {
	// "发送验证码" is not a submit by itself…
	if v := Check("发送验证码", "请输入验证码"); v.Decision != Allow {
		t.Errorf("Check(发送验证码, no amount): want Allow, got %v (%s)", v.Decision, v.Reason)
	}
	// …but with an amount on screen the same label becomes a submit.
	if v := Check("发送验证码", "应付 ¥99.00"); v.Decision != Ask {
		t.Errorf("Check(发送验证码, ¥99): want Ask, got %v", v.Decision)
	}
	if v := Check("确认", "总计 $12.50"); v.Decision != Ask {
		t.Errorf("Check(确认, $12.50): want Ask, got %v", v.Decision)
	}
}

func TestHarmlessAllows(t *testing.T) {
	cases := []struct{ target, screen string }{
		{"取消", "付款 ¥99.00"},    // screen shows 付款, target is 取消
		{"返回", "确认支付 ¥199.00"}, // screen shows submit words, target is 返回
		{"发送验证码", "请输入验证码"},    // weak word inside a longer label, no amount
		{"", "今天天气晴朗"},         // unknown target, no amount, no submit word
		{"下一页", "商品列表"},
		{"点赞", "视频"},
		{"搜索", "输入关键词"},
	}
	for _, c := range cases {
		v := Check(c.target, c.screen)
		if v.Decision != Allow {
			t.Errorf("Check(%q, %q): want Allow, got %v (%s)", c.target, c.screen, v.Decision, v.Reason)
		}
	}
}

func TestUnknownTargetWithAmountAndSubmitWordAsks(t *testing.T) {
	v := Check("", "确认支付 ¥199.00 立即付款")
	if v.Decision != Ask {
		t.Errorf("want Ask for unknown target on a payment screen, got %v", v.Decision)
	}
}

func TestHasAmount(t *testing.T) {
	for _, s := range []string{"¥99.00", "￥1,299", "$12.50", "99元", "CNY 100", "100 USD"} {
		if !HasAmount(s) {
			t.Errorf("HasAmount(%q): want true", s)
		}
	}
	for _, s := range []string{"今天 99 个人", "第 12 页", "100%", "¥"} {
		if HasAmount(s) {
			t.Errorf("HasAmount(%q): want false", s)
		}
	}
}

func TestIsSubmitText(t *testing.T) {
	if ok, kw := IsSubmitText("付款"); !ok || kw != "付款" {
		t.Errorf("IsSubmitText(付款): want (true,付款), got (%v,%q)", ok, kw)
	}
	if ok, _ := IsSubmitText("发送验证码"); ok {
		t.Error("IsSubmitText(发送验证码): want false (weak word in longer label)")
	}
	if ok, _ := IsSubmitText(""); ok {
		t.Error("IsSubmitText(\"\"): want false")
	}
}

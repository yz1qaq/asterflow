package skill

import (
	"errors"
	"strings"
	"testing"
)

func TestParseSkill(t *testing.T) {
	raw := "---\nname: order_exception_triage\ndescription: 核实订单\nallowed-tools: [get_order]\nallowed-kbs: [refund]\ndisable-model-invocation: true\nrequires_network: true\n---\n\n读取订单\n\n---\n核对库存\n"
	fm, body, err := ParseSkill(strings.ReplaceAll(raw, "\n", "\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if fm.Name != "order_exception_triage" || fm.Description != "核实订单" ||
		len(fm.AllowedTools) != 1 || fm.AllowedTools[0] != "get_order" ||
		len(fm.AllowedKBs) != 1 || fm.AllowedKBs[0] != "refund" ||
		!fm.DisableModelInvocation || !fm.RequiresNetwork {
		t.Fatalf("unexpected declarations: %+v", fm)
	}
	if body != "读取订单\n\n---\n核对库存\n" {
		t.Fatalf("unexpected body: %q", body)
	}
}

func TestParseSkillErrors(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want error
	}{
		{"name: example", ErrNoFrontmatter},
		{"---\nname: example\n", ErrMalformed},
	} {
		if _, _, err := ParseSkill(tc.raw); !errors.Is(err, tc.want) {
			t.Errorf("got %v, want %v", err, tc.want)
		}
	}
	if _, _, err := ParseSkill("---\nallowed-tools: [\n---\n正文"); err == nil {
		t.Error("expected YAML error")
	}
}

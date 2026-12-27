package skillrunner

import (
	"reflect"
	"testing"

	einoskill "github.com/cloudwego/eino/adk/middlewares/skill"
)

func TestBackendPinnedSkills(t *testing.T) {
	ctx := t.Context()
	specs := []Spec{
		{Name: "logistics", Description: "tracking", Body: "track order"},
		{Name: "refund", Description: "refund order", Body: "refund v1"},
	}
	var backend einoskill.Backend = NewBackend(specs)
	specs[1] = Spec{Name: "refund", Body: "refund v2"}
	list, err := backend.List(ctx)
	want := []einoskill.FrontMatter{{Name: "logistics", Description: "tracking"}, {Name: "refund", Description: "refund order"}}
	if err != nil || !reflect.DeepEqual(list, want) {
		t.Fatalf("list = %#v, err %v", list, err)
	}
	got, err := backend.Get(ctx, "refund")
	if err != nil || got.FrontMatter != want[1] || got.Content != "refund v1" {
		t.Fatalf("get = %#v, err %v", got, err)
	}
	for _, name := range []string{"unknown", "Refund", ""} {
		if _, err := backend.Get(ctx, name); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	empty := NewBackend(nil)
	if list, err := empty.List(ctx); err != nil || len(list) != 0 {
		t.Fatalf("empty list = %+v %v", list, err)
	}
	if _, err := empty.Get(ctx, "refund"); err == nil {
		t.Fatal("empty backend allowed refund")
	}
}

func TestDetectExplicit(t *testing.T) {
	specs := []Spec{
		{Name: "logistics"},
		{Name: "refund", DisableModelInvocation: true},
	}
	for _, tc := range []struct {
		text string
		name string
		ok   bool
	}{
		{"/skill refund 订单 123", "refund", true},
		{"  /refund\t订单 123  ", "refund", true},
		{"/skill   logistics", "logistics", true},
		{"我想退款", "", false},
		{"帮我 /refund", "", false},
		{"\t  ", "", false},
		{"/", "", false},
		{"/unknown", "unknown", false},
		{"/Refund", "Refund", false},
	} {
		name, ok := DetectExplicit(tc.text, specs)
		if name != tc.name || ok != tc.ok {
			t.Errorf("DetectExplicit(%q) = %q, %v, want %q, %v", tc.text, name, ok, tc.name, tc.ok)
		}
	}
	if _, ok := DetectExplicit("/refund", nil); ok {
		t.Fatal("unbound skill accepted")
	}
}

func TestL2Message(t *testing.T) {
	spec := Spec{Name: "refund", Description: "处理退款", Body: "先查询订单。\n再核对退款条件。"}
	want := "[激活技能 refund]\n\n先查询订单。\n再核对退款条件。"
	if got := L2Message(spec); got != want {
		t.Fatalf("L2Message = %q, want %q", got, want)
	}
}

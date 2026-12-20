package transport

import (
	"context"
	"strings"
	"testing"

	"github.com/qubeekio/micro-docs"
)

type guideFixture struct {
	fixture
	saved microdocs.GuideConfig
}

func (f *guideFixture) Guides(context.Context, string, string) ([]microdocs.GuideConfig, error) {
	return []microdocs.GuideConfig{f.saved, {Product: "other", Locale: "ru", Version: "1.0"}}, nil
}
func (f *guideFixture) SaveGuides(_ context.Context, c microdocs.GuideConfig) (microdocs.GuideConfig, error) {
	c.Revision++
	f.saved = c
	return c, nil
}

func TestGuidePermissions(t *testing.T) {
	f := new(guideFixture)
	const data = `{"product":"frame","version":"1.0","locale":"ru","revision":0,"guides":[{"key":"users","title":"Users","landing":"intro","roots":["users"],"groupLabels":{"users":"Start"}}]}`
	for _, scopes := range []string{`["docs:read","versions:manage"]`, `["docs:read","docs:publish"]`} {
		rejected(t, connect(t, authenticated(t, f, nil, `["frame"]`, scopes)), "save_guides", data, "")
	}
	editor := connect(t, authenticated(t, f, nil, `["frame"]`, allScopes))
	rejected(t, editor, "save_guides", strings.Replace(data, "frame", "other", 1), "not found")
	call(t, editor, "save_guides", data)
	reader := connect(t, MCP(f, false))
	rejected(t, reader, "save_guides", data, "")
	got := call(t, reader, "list_guides", `{"product":"frame","locale":"ru"}`)
	if !strings.Contains(got, "Start") || strings.Contains(got, "other") {
		t.Fatal(got)
	}
}

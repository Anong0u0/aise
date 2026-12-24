package startup

import (
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

type openInput struct{ t *testing.T }

func (r openInput) Read([]byte) (int, error) {
	r.t.Fatal("hook waited for EOF after the first event")
	return 0, io.EOF
}

func TestSplitEvent(t *testing.T) {
	raw := `{"nested":{"value":"}\\\"{"},"prompt":"old","padding":"` + strings.Repeat("a", 8200) +
		`","prompt":"\u0061ise 新\"名","session_id":"sid"}`
	in := io.MultiReader(iotest.OneByteReader(strings.NewReader(raw)), openInput{t})
	if got := ReadHook("codex", in); got == nil || got.SessionID != "sid" || got.Name != `新"名` {
		t.Fatalf("split event: %+v", got)
	}
	if got := ReadHook("agy", strings.NewReader(`{"prompt":"aise first","prompt":"continue"}`)); got != nil {
		t.Fatalf("did not use the final prompt: %+v", got)
	}
}

func TestPromptPrefix(t *testing.T) {
	for _, s := range []string{`　aise`, `\taise`, `a\u0069se`, `ais\u0065`} {
		raw := `{"prompt":"` + s + ` sample","session_id":"one"}`
		if got := ReadHook("codex", strings.NewReader(raw)); got == nil || got.Name != "sample" {
			t.Fatalf("lost prefix %q", s)
		}
	}
	in := io.MultiReader(strings.NewReader(`{"prompt": !`), openInput{t})
	if got := ReadHook("codex", in); got != nil {
		t.Fatal("accepted invalid hook event")
	}
}

func TestIsHookTool(t *testing.T) {
	for _, tool := range []string{"claude", "codex", "agy", "pi", "omp"} {
		if !IsHookTool(tool) {
			t.Errorf("%q should be a hook tool", tool)
		}
	}
	for _, bad := range []string{"", "--help", "other"} {
		if IsHookTool(bad) {
			t.Errorf("%q should not be a hook tool", bad)
		}
	}
}

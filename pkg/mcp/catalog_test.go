package mcp

import (
	"sort"
	"testing"
)

func TestToolCatalogEmbedded(t *testing.T) {
	reg := ToolSchemaRegistry()
	if len(reg) != expectedCatalogToolCount() {
		t.Fatalf("tool count = %d, want %d", len(reg), expectedCatalogToolCount())
	}
	seen := map[string]bool{}
	names := make([]string, len(reg))
	for i, d := range reg {
		if seen[d.Name] {
			t.Fatalf("duplicate tool %q", d.Name)
		}
		seen[d.Name] = true
		names[i] = d.Name
		if d.Category == "" || d.Risk == "" || d.Description == "" || d.InputSchema == nil {
			t.Fatalf("tool %q has empty fields", d.Name)
		}
		if d.Annotations != makeAnnotations(d.Risk) {
			t.Fatalf("tool %q annotations do not match risk %q", d.Name, d.Risk)
		}
	}
	if !sort.StringsAreSorted(names) {
		t.Fatal("registry not sorted by name")
	}
}

func TestToolCatalogTypedSchemas(t *testing.T) {
	for _, d := range ToolSchemaRegistry() {
		if d.Name != "project_create" {
			continue
		}
		if _, ok := d.InputSchema["required"].([]string); !ok {
			t.Fatalf("required is %T, want []string", d.InputSchema["required"])
		}
		props := d.InputSchema["properties"].(map[string]any)
		if _, ok := props["template"].(map[string]any)["enum"].([]string); !ok {
			t.Fatal("enum is not []string")
		}
		return
	}
	t.Fatal("project_create missing")
}

func TestBuiltinPromptsRender(t *testing.T) {
	res, err := renderPrompt("reduce-transonic-wave-drag", map[string]string{"design_mach": "1.2"})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Messages[0].Content.Text
	want := "Reduce transonic/supersonic wave drag at M=1.2 (target reduction 20%):"
	if len(text) < len(want) || text[:len(want)] != want {
		t.Fatalf("unexpected prompt text: %q", text)
	}
	if _, err := renderPrompt("nope", nil); err == nil {
		t.Fatal("expected error for unknown prompt")
	}
	if n := len(BuiltinPrompts()); n != 5 {
		t.Fatalf("prompts = %d, want 5", n)
	}
	if n, m := len(StaticResources()), len(ResourceTemplates()); n != 7 || m != 11 {
		t.Fatalf("resources = %d/%d, want 7/11", n, m)
	}
}

package render

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateAndPreserveOutput(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "review.html")
	// A deterministic dot substitute also checks that stderr and failures are surfaced.
	dot := filepath.Join(dir, "dot")
	if err := os.WriteFile(dot, []byte("#!/bin/sh\nprintf '<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	mp, ap := "../model/testdata/model.yaml", "../model/testdata/annotations.yaml"
	if err := Generate(mp, ap, out); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"inventory/Part", "warehouse.parts", "shipment_part_fk", "part_id → id", "dispatch_shipment", "Schema only", "Source:"} {
		if !strings.Contains(string(first), want) {
			t.Errorf("missing %q", want)
		}
	}
	if err := Generate(mp, ap, out); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(out)
	if string(first) != string(second) {
		t.Error("output is not deterministic")
	}
	if err := os.WriteFile(dot, []byte("#!/bin/sh\nprintf 'broken graph' >&2\nexit 4\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := Generate(mp, ap, out); err == nil || !strings.Contains(err.Error(), "broken graph") {
		t.Fatalf("missing dot diagnostic: %v", err)
	}
	after, _ := os.ReadFile(out)
	if string(after) != string(first) {
		t.Error("failure replaced output")
	}
	if err := Generate("missing.yaml", ap, out); err == nil {
		t.Error("missing input accepted")
	}
	after, _ = os.ReadFile(out)
	if string(after) != string(first) {
		t.Error("invalid input replaced output")
	}
	if err := os.Remove(dot); err != nil {
		t.Fatal(err)
	}
	if err := Generate(mp, ap, out); err == nil || !strings.Contains(err.Error(), "dot") {
		t.Fatalf("missing startup diagnostic: %v", err)
	}
}

func TestEscaping(t *testing.T) {
	dir := t.TempDir()
	dot := filepath.Join(dir, "dot")
	if err := os.WriteFile(dot, []byte("#!/bin/sh\nprintf '<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	annotation := filepath.Join(dir, "annotations.yaml")
	content := "---\n\nschema_version: 1\nsystems:\n  workshop:\n    description: '<script>alert(1)</script>'\n"
	if err := os.WriteFile(annotation, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.html")
	if err := Generate("../model/testdata/model.yaml", annotation, out); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	if strings.Contains(string(b), "<script>alert(1)</script>") || !strings.Contains(string(b), "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatal("annotation not escaped")
	}
}

package main

import (
	"context"
	"strings"
	"testing"
)

func TestNoImplicitDatabaseOrCommand(t *testing.T) {
	t.Setenv("EXAMPLE_CONFIG_FILE", "")
	t.Setenv("EXAMPLE_NACOS_HOST", "")
	t.Setenv("EXAMPLE_NACOS_DATA_ID", "")
	if err := run(context.Background(), []string{"migrate"}); err == nil || !strings.Contains(err.Error(), "main") {
		t.Fatalf("empty configuration should not invent a data source: %v", err)
	}
	if err := run(context.Background(), nil); err == nil {
		t.Fatal("missing command accepted")
	}
	t.Setenv("EXAMPLE_NACOS_DATA_ID", "example.json")
	if err := run(context.Background(), []string{"migrate"}); err == nil || !strings.Contains(err.Error(), "Nacos host") {
		t.Fatalf("data ID without Nacos host accepted: %v", err)
	}
}

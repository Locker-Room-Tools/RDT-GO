package main

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestManagedBundleCLIReapply(t *testing.T) {
	t.Chdir(t.TempDir())
	const stack = "format_version: 1\npresets: [{id: redis, params: {image: redis:7-alpine}}]\n"
	writeTUIFile(t, "stack.yaml", stack)
	const original = "# my settings\nservices:\n  app:\n    image: alpine\n"
	writeTUIFile(t, "compose.yml", original)
	apply := []string{"bundle", "apply", "stack.yaml"}
	result, err := callJSON(t, apply...)
	first := decodeResult[bundlePlanResult](t, result, err)
	if first.Status != "applied" || !first.HasDrift() {
		t.Fatalf("first apply: %s", result.Result)
	}
	data, err := os.ReadFile("compose.yml")
	if err != nil || !bytes.Contains(data, []byte("redis:7-alpine")) || !bytes.Contains(data, []byte("# my settings\nservices:\n")) ||
		!bytes.Contains(data, []byte("  app:\n    image: alpine\n")) {
		t.Fatalf("unexpected first write: %s, %v", data, err)
	}
	before, err := callJSON(t, "history", "-f", "compose.yml")
	if err != nil || !bytes.Contains(before.Result, []byte("bundle_apply")) {
		t.Fatalf("missing managed history: %+v", before)
	}
	var text bytes.Buffer
	if err := run(apply, nil, &text); err != nil || !strings.Contains(text.String(), "No changes.") {
		t.Fatalf("unexpected second apply: %s, %v", &text, err)
	}
	if _, err := callJSON(t, "bundle", "plan", "stack.yaml", "--check"); err != nil {
		t.Fatalf("same bundle should pass --check: %v", err)
	}
	if _, err := callJSON(t, "add", "--bundle", "stack.yaml"); err == nil {
		t.Fatal("legacy add should still reject existing services")
	}
	writeTUIFile(t, "stack.yaml", strings.Replace(stack, "redis:7", "redis:8", 1))
	if out, err := callJSON(t, apply...); err == nil || !bytes.Contains(out.Result, []byte(`"status":"update"`)) {
		t.Fatalf("expected update opt-in refusal with plan: %+v, %v", out, err)
	}
	checkTUIFile(t, "compose.yml", string(data))
	after, err := callJSON(t, "history", "-f", "compose.yml")
	if err != nil || !bytes.Equal(before.Result, after.Result) {
		t.Fatalf("no-op or refusal changed history: %s, %v", after.Result, err)
	}
	text.Reset()
	if err := run(append(apply, "--update"), nil, &text); err != nil || !strings.Contains(text.String(), "Bundle applied.") {
		t.Fatalf("update failed: %s, %v", &text, err)
	}
	checkTUIFile(t, "compose.yml", strings.Replace(string(data), "redis:7", "redis:8", 1))
	if _, err := os.Stat("compose.yaml"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected default target: %v", err)
	}
}

func TestManagedApplyRejectsInvalidInput(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{{}, {"stack.yaml", "--check"}, {"stack.yaml", "--base", "a.yaml"}, {"x", "y"}} {
		if _, err := callJSON(t, append([]string{"bundle", "apply"}, args...)...); err == nil {
			t.Fatalf("accepted %q", args)
		}
	}
	if result, err := callJSON(t, "bundle", "apply", "-h"); err != nil || !bytes.Contains(result.Result, []byte("--update")) {
		t.Fatalf("invalid help: %+v, %v", result, err)
	}
}

func TestManagedBundleDigestWorkflow(t *testing.T) {
	t.Chdir(t.TempDir())
	const stack = "format_version: 1\npresets: [{id: redis, params: {image: redis:8-alpine}}]\n"
	const image = "redis:8-alpine"
	digest := "sha256:" + strings.Repeat("a", 64)
	writeTUIFile(t, "stack.yaml", stack)
	writeTUIFile(t, "compose.yaml", "services: {cache: {image: redis:8-alpine}}\n")
	apply := []string{"bundle", "apply", "stack.yaml", "-f", "compose.yaml"}
	plan := []string{"bundle", "plan", "stack.yaml", "-f", "compose.yaml"}
	if _, err := callJSON(t, apply...); err != nil {
		t.Fatal(err)
	}
	pin := func(service string) error {
		_, err := callJSON(t, "compose", "image-digests", "-f", "compose.yaml", "--service", service, "--expect-image", image, "--apply", digest)
		return err
	}
	if err := pin("cache"); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile("compose.yaml")
	if err != nil || !bytes.Contains(before, []byte(digest)) {
		t.Fatalf("unmanaged pin: %v", err)
	}
	if err := pin("redis"); err == nil {
		t.Fatal("direct managed image write succeeded")
	}
	checkTUIFile(t, "compose.yaml", string(before))
	if _, err := callJSON(t, append(plan, "--check")...); err != nil {
		t.Fatal(err)
	}
	writeTUIFile(t, "stack.yaml", strings.Replace(stack, image, image+"@"+digest, 1))
	if out, err := callJSON(t, plan...); err != nil || bytes.Contains(out.Result, []byte(digest)) {
		t.Fatalf("default plan: %s %v", out.Result, err)
	}
	var out bytes.Buffer
	if err := run(append(plan, "--diff"), nil, &out); err != nil || !strings.Contains(out.String(), "- image: "+image+"\n  + image: "+image+"@"+digest) {
		t.Fatalf("diff: %s %v", &out, err)
	}
	if result, err := callJSON(t, append(plan, "--check", "--diff")...); err == nil || !bytes.Contains(result.Result, []byte(`"diff":"- image: redis:8-alpine\n+ image: redis:8-alpine@`+digest)) {
		t.Fatalf("check: %s %v", result.Result, err)
	}
	checkTUIFile(t, "compose.yaml", string(before))
	if _, err := callJSON(t, append(apply, "--update")...); err != nil {
		t.Fatal(err)
	}
	if _, err := callJSON(t, append(plan, "--check")...); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("compose.yaml")
	if err != nil || bytes.Count(data, []byte(digest)) != 2 {
		t.Fatalf("managed pin: %s %v", data, err)
	}
	writeTUIFile(t, "compose.yaml", strings.ReplaceAll(string(data), digest, "sha256:"+strings.Repeat("b", 64)))
	if result, err := callJSON(t, append(plan, "--diff")...); err == nil || !bytes.Contains(result.Result, []byte("manual_edit")) || bytes.Contains(result.Result, []byte("sha256:")) {
		t.Fatalf("manual edit: %s %v", result.Result, err)
	}
}

func TestManagedSQLProfile(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("RDT_SALES_DB_MYSQL_ROOT_PASSWORD", "private-value")
	writeTUIFile(t, "stack.yaml", `format_version: 2
presets:
  - {id: phpmyadmin, name: sales-ui, references: {db_host: sales-db}}
  - {id: mysql, name: sales-db}
  - {id: mysql, name: users-db}
  - {id: mariadb, name: reports-db}
profiles:
  local:
    sales-db: {publish: true, port: 13306}
`)
	apply := []string{"bundle", "apply", "stack.yaml", "--profile", "local"}
	plan := []string{"bundle", "plan", "stack.yaml", "--profile", "local"}
	if _, err := callJSON(t, plan...); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("compose.yaml"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("preview created output: %v", err)
	}
	if _, err := callJSON(t, apply...); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sales-db-data:/var/lib/mysql", "reports-db-data:/var/lib/mysql", "users-db-data:/var/lib/mysql", "RDT_SALES_DB_MYSQL_ROOT_PASSWORD", "RDT_USERS_DB_MYSQL_ROOT_PASSWORD", "RDT_REPORTS_DB_MARIADB_ROOT_PASSWORD", "127.0.0.1:13306:3306", `PMA_HOST: "sales-db"`, `PMA_PORT: "3306"`, "condition: service_healthy"} {
		if !bytes.Contains(data, []byte(want)) {
			t.Errorf("missing %q", want)
		}
	}
	for _, bad := range []string{"private-value", "sales-ui-data", "PMA_PASSWORD", "PMA_USER"} {
		if bytes.Contains(data, []byte(bad)) {
			t.Errorf("unexpected %q", bad)
		}
	}
	if _, err := callJSON(t, append(plan, "--check")...); err != nil {
		t.Fatal(err)
	}
	if response, err := callJSON(t, apply...); err != nil || !bytes.Contains(response.Result, []byte(`"status":"unchanged"`)) {
		t.Fatalf("replay: %s %v", response.Result, err)
	}
	checkTUIFile(t, "compose.yaml", string(data))
}

package add

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestInspectComposeAppliesServiceAndDependencyOverrides(t *testing.T) {
	dir := t.TempDir()
	paths := ComposeFiles{Base: filepath.Join(dir, "base.yaml"), Output: filepath.Join(dir, "compose.yaml")}
	writeFixture(t, paths.Base, `x-dependencies: &common
  db: {condition: service_started}
  old: {condition: service_started}
services:
  app: {depends_on: *common}
  worker: {depends_on: [cache]}
  db: {}
  old: {}
  cache: {}
`)
	writeFixture(t, paths.Output, `services:
  app:
    depends_on:
      old: !reset null
      cache: {condition: service_started}
  worker: !override {depends_on: [db]}
  old: !reset null
`)
	want := []ComposeService{
		{Name: "app", DependsOn: []string{"cache", "db"}},
		{Name: "cache", DependsOn: []string{}},
		{Name: "db", DependsOn: []string{}},
		{Name: "worker", DependsOn: []string{"db"}},
	}
	got, err := InspectCompose(paths)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("inspect Compose = %+v, %v, want %+v", got, err, want)
	}
}

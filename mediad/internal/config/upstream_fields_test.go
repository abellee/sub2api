package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestUpstreamFieldsUpgradeUpdateDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"max_concurrent":12}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{PersistCredentials: true}
	store, err := OpenSettings(path, cfg)
	if err != nil {
		t.Fatal(err)
	}
	next := store.Active()
	if len(next.UpstreamFields) != 1 || !next.UpstreamFields[0].QueryByTaskID || next.MaxConcurrent != 12 {
		t.Fatal("missing default on upgrade")
	}
	if err := json.Unmarshal([]byte(`{"upstream_fields":[{"domain":" API.Example.Com. ","field":"price","type":"number","value":"1.25","enabled":true}]}`), &next); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(next); err != nil {
		t.Fatal(err)
	}
	f := store.Active().UpstreamFields[0]
	if f.Domain != "api.example.com" || f.Path != "" || f.QueryByTaskID || store.View()["restart_required"] != false {
		t.Fatal(f)
	}
	if err := json.Unmarshal([]byte(`{"upstream_fields":[]}`), &next); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(next); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenSettings(path, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.Active().UpstreamFields) != 0 {
		t.Fatal("deleted rule came back")
	}
}

func TestRejectInvalidUpstreamFields(t *testing.T) {
	valid := DefaultSettings(Config{}).UpstreamFields[0]
	for _, edit := range []func(*UpstreamField){
		func(f *UpstreamField) { f.Domain = "https://api.example.com" }, func(f *UpstreamField) { f.Domain = "*.example.com" },
		func(f *UpstreamField) { f.Path = "videos" }, func(f *UpstreamField) { f.Field = " " }, func(f *UpstreamField) { f.Value = "{credential}" },
		func(f *UpstreamField) { f.Value = "{model}" }, func(f *UpstreamField) { f.Type = "boolean"; f.Value = "1"; f.QueryByTaskID = false },
		func(f *UpstreamField) { f.Type = "number"; f.Value = "01"; f.QueryByTaskID = false },
	} {
		f := valid
		edit(&f)
		if validateUpstreamFields([]UpstreamField{f}) == nil {
			t.Errorf("accepted %+v", f)
		}
	}
	if validateUpstreamFields([]UpstreamField{valid, valid}) == nil {
		t.Error("duplicate accepted")
	}
}

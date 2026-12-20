package config

import (
	"os"
	"runtime"
	"testing"
)

func TestSaveIsPrivate(t *testing.T) {
	t.Setenv("PRIVATIZE_CONFIG_DIR", t.TempDir())
	t.Setenv("PRIVATIZE_API_KEY", "")
	if err := Save(Config{LicenseKey: "pvz_cli_x"}); err != nil {
		t.Fatal(err)
	}
	p, _ := Path()
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	c, err := Load()
	if err != nil || c.LicenseKey != "pvz_cli_x" {
		t.Fatalf("%+v %v", c, err)
	}
	if k, src := Key(); k != "pvz_cli_x" || src != "licence" {
		t.Fatal(k, src)
	}
	t.Setenv("PRIVATIZE_API_KEY", "pvz_test_sk_y")
	if k, src := Key(); k != "pvz_test_sk_y" || src != "PRIVATIZE_API_KEY" {
		t.Fatal(k, src)
	}
}

func TestKeys(t *testing.T) {
	if kind, _, ok := KeyKind("pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01"); !ok || kind != "demo" {
		t.Fatal(kind, ok)
	}
	// checksum: base62(crc32(body), 6)
	body := "abcdefghijklmnopqrstuvwxyzABCD"
	key := "pvz_cli_" + body + checksumFor(body)
	if kind, _, ok := KeyKind(key); !ok || kind != "cli" {
		t.Fatal(key, kind, ok)
	}
	if _, _, ok := KeyKind(key[:len(key)-1] + "Z"); ok && key[len(key)-1] != 'Z' {
		t.Fatal("bad checksum accepted")
	}
	if _, _, ok := KeyKind("pvz_cli_short"); ok {
		t.Fatal("short key accepted")
	}
	if Mask(key) != "pvz_cli_…"+key[len(key)-4:] {
		t.Fatal(Mask(key))
	}
}

func TestAPIBase(t *testing.T) {
	t.Setenv("PRIVATIZE_API_BASE", "http://localhost:8917/")
	if APIBase() != "http://localhost:8917" {
		t.Fatal(APIBase())
	}
	t.Setenv("PRIVATIZE_API_BASE", "")
	if APIBase() != DefaultAPIBase {
		t.Fatal(APIBase())
	}
}

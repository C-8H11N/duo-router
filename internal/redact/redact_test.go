package redact

import (
	"strings"
	"testing"
)

func TestRedactSecrets(t *testing.T) {
	in := "目标 acme-corp.com，IP 10.20.30.40，邮箱 admin@acme-corp.com，" +
		"api_key=sk-abc123def456，Cookie: session=abc，Authorization: Bearer abcdefghijklmnop，" +
		"手机 13812345678，身份证 11010119900101123X。"
	out, hits := Redact(in)
	if hits == 0 {
		t.Fatalf("expected hits, got 0")
	}
	for _, secret := range []string{"acme-corp.com", "10.20.30.40", "admin@acme-corp.com", "sk-abc123def456", "13812345678"} {
		if strings.Contains(out, secret) {
			t.Fatalf("secret %q survived: %s", secret, out)
		}
	}
	for _, marker := range []string{"example.com", "10.0.0.1", "user@example.com", "<REDACTED>"} {
		if !strings.Contains(out, marker) {
			t.Fatalf("marker %q missing: %s", marker, out)
		}
	}
}

func TestRedactLeavesCodeAlone(t *testing.T) {
	in := "看 index.php 里的 foo($id) 和 config.json，版本 v1.2.3，调用 fmt.Println 输出 app.js"
	out, hits := Redact(in)
	if hits != 0 {
		t.Fatalf("expected no substitutions, got %d: %s", hits, out)
	}
	if out != in {
		t.Fatalf("text changed unexpectedly: %s", out)
	}
}

func TestRedactIdempotent(t *testing.T) {
	in := "IP 10.0.0.1，域名 example.com，邮箱 user@example.com，Key <REDACTED>"
	out, hits := Redact(in)
	if hits != 0 {
		t.Fatalf("placeholders should not be re-redacted, hits=%d out=%s", hits, out)
	}
	if out != in {
		t.Fatalf("idempotency broken: %s", out)
	}
}

func TestRedactPrivateKey(t *testing.T) {
	in := "-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEA\n-----END RSA PRIVATE KEY-----"
	out, _ := Redact(in)
	if strings.Contains(out, "MIIEowIBAAKCAQEA") {
		t.Fatalf("private key not redacted: %s", out)
	}
}

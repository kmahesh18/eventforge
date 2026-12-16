package webhooks

import "testing"

func TestWebhookHMACSigningAndVerification(t *testing.T) {
	secret := "whsec_test_secret_12345"
	body := []byte(`{"event":"job.succeeded","job_id":"abc"}`)
	hdr := SignPayload(secret, 1734160000, body)
	if !VerifySignature(secret, hdr, body) {
		t.Fatalf("expected signature verification to pass for %s", hdr)
	}
	if VerifySignature("wrong-secret", hdr, body) {
		t.Fatal("expected wrong secret to fail verification")
	}
	if VerifySignature(secret, hdr, []byte(`{"tampered":true}`)) {
		t.Fatal("expected tampered body to fail verification")
	}
}

func TestWebhookSSRFProtection(t *testing.T) {
	blocked := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://127.0.0.1:8080/internal",
		"http://10.0.0.5/hook",
		"ftp://example.com/hook",
	}
	for _, u := range blocked {
		if err := ValidateWebhookURL(u); err == nil {
			t.Fatalf("expected SSRF URL %q to be blocked", u)
		}
	}

	t.Setenv("WEBHOOK_ALLOW_LOCAL_DEMO_URL", "http://127.0.0.1:9999/")
	if err := ValidateWebhookURL("http://127.0.0.1:9999/receive"); err != nil {
		t.Fatalf("expected explicitly allowed local demo URL to pass, got %v", err)
	}
}

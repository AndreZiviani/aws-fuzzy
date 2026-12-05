package keyring

import (
	"encoding/hex"
	"testing"
)

// These tests only cover the pure helpers of the macOS backend. None of them
// runs the security CLI or opens the keychain.

func TestEncodeDecodeSecretRoundTrip(t *testing.T) {
	for _, secret := range []string{"", "plain", "multi\nline\n", "café ☃", " padded ", "go-keyring-base64:inner"} {
		enc := encodeSecret(secret)
		if len(enc) < len(base64EncodingPrefix) || enc[:len(base64EncodingPrefix)] != base64EncodingPrefix {
			t.Errorf("encodeSecret(%q) = %q, missing prefix", secret, enc)
		}
		got, err := decodeSecret(enc)
		if err != nil || got != secret {
			t.Errorf("decodeSecret(encodeSecret(%q)) = %q, %v", secret, got, err)
		}
	}
}

func TestDecodeSecret(t *testing.T) {
	tests := []struct {
		name    string
		out     string
		want    string
		wantErr bool
	}{
		{name: "plain value with newline from the CLI", out: "hunter2\n", want: "hunter2"},
		{name: "base64 prefix", out: "go-keyring-base64:aGVsbG8=\n", want: "hello"},
		{name: "hex prefix written by older versions", out: "go-keyring-encoded:" + hex.EncodeToString([]byte("hello")) + "\n", want: "hello"},
		{name: "invalid base64", out: "go-keyring-base64:!!!\n", wantErr: true},
		{name: "invalid hex", out: "go-keyring-encoded:zz\n", wantErr: true},
		{name: "prefix must be at the start", out: "x go-keyring-base64:aGVsbG8=", want: "x go-keyring-base64:aGVsbG8="},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeSecret(tc.out)
			if (err != nil) != tc.wantErr {
				t.Fatalf("decodeSecret(%q) error = %v, wantErr %v", tc.out, err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("decodeSecret(%q) = %q, want %q", tc.out, got, tc.want)
			}
		})
	}
}

func TestSecurityOutputClassification(t *testing.T) {
	tests := []struct {
		name         string
		out          string
		wantNotFound bool
		wantTooBig   bool
	}{
		{name: "missing item", out: "security: SecKeychainSearchCopyNext: The specified item could not be found in the keychain.\n", wantNotFound: true},
		{name: "data too long", out: "security: SecKeychainItemCreateFromContent (<unknown>): Data too long\n", wantTooBig: true},
		{name: "value too large", out: "value is too large", wantTooBig: true},
		{name: "unrelated failure", out: "security: User interaction is not allowed.\n"},
		{name: "empty", out: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isNotFoundOutput([]byte(tc.out)); got != tc.wantNotFound {
				t.Errorf("isNotFoundOutput = %v, want %v", got, tc.wantNotFound)
			}
			if got := isTooBigOutput([]byte(tc.out)); got != tc.wantTooBig {
				t.Errorf("isTooBigOutput = %v, want %v", got, tc.wantTooBig)
			}
		})
	}
}

// DeleteAll with an empty service returns before running the CLI.
func TestDeleteAllRefusesEmptyService(t *testing.T) {
	if err := (macOSXKeychain{}).DeleteAll(""); err != ErrKeyringNotFound {
		t.Fatalf("DeleteAll(\"\") = %v, want ErrKeyringNotFound", err)
	}
}

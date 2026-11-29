package scale

import (
	"bytes"
	"encoding/hex"
	"reflect"
	"slices"
	"testing"
)

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDeriveHKDF(t *testing.T) {
	cases := []struct {
		name    string
		token   []byte
		appRand []byte
		devRand []byte
		keys    SessionKeys
	}{
		{
			name:    "random",
			token:   mustHex(t, "0102030405060708090a0b0c"),
			appRand: mustHex(t, "101112131415161718191a1b1c1d1e1f"),
			devRand: mustHex(t, "202122232425262728292a2b2c2d2e2f"),
			keys: SessionKeys{
				DevKey: mustHex(t, "13b1bdd213cff480dcb1cb2e06a19756"),
				AppKey: mustHex(t, "d0eaa58419c2cec8d7bbc7d35eecd3dc"),
				DevIv:  mustHex(t, "20465160"),
				AppIv:  mustHex(t, "667a1952"),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			derKeys := DeriveLoginKeys(
				tc.token,
				tc.appRand,
				tc.devRand,
			)
			if !reflect.DeepEqual(tc.keys, *derKeys) {
				t.Errorf("derived keys mismatch:\n got:  %x\n want: %x", *derKeys, tc.keys)
			}
		})
	}
}

func TestHmac(t *testing.T) {
	cases := []struct {
		name       string
		token      []byte
		appRand    []byte
		devRand    []byte
		hmacDevApp []byte
		hmacAppDev []byte
	}{
		{
			name:       "random",
			token:      mustHex(t, "0102030405060708090a0b0c"),
			appRand:    mustHex(t, "101112131415161718191a1b1c1d1e1f"),
			devRand:    mustHex(t, "202122232425262728292a2b2c2d2e2f"),
			hmacDevApp: mustHex(t, "914b1847d9bdd6f6176aac86e4ff8ddcd8ff00b35657897a235dbb2f6de1b51f"),
			hmacAppDev: mustHex(t, "d6fc9165bacbbab2e862e45c9a1e94cfc85c41b07938c8ce04291fe8c8ab4611"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !slices.Equal(
				hmacSHA256(tc.token, slices.Concat(tc.appRand, tc.devRand)),
				tc.hmacAppDev,
			) {
				t.Errorf("HMAC mismatch:\n got:  %x\n want: %x",
					hmacSHA256(tc.token, slices.Concat(tc.appRand, tc.devRand)),
					tc.hmacAppDev,
				)
			}

			if !slices.Equal(
				hmacSHA256(tc.token, slices.Concat(tc.devRand, tc.appRand)),
				tc.hmacDevApp,
			) {
				t.Errorf("HMAC mismatch:\n got:  %x\n want: %x",
					hmacSHA256(tc.token, slices.Concat(tc.devRand, tc.appRand)),
					tc.hmacDevApp,
				)
			}
		})
	}
}

func TestCMTP(t *testing.T) {
	cases := []struct {
		name      string
		token     []byte
		keys      *SessionKeys
		wire      []byte
		plaintext []byte
		device    []byte
	}{
		{
			name:  "generated data",
			token: mustHex(t, "0102030405060708090a0b0c"),
			keys: &SessionKeys{
				DevKey: mustHex(t, "13b1bdd213cff480dcb1cb2e06a19756"),
				AppKey: mustHex(t, "d0eaa58419c2cec8d7bbc7d35eecd3dc"),
				DevIv:  mustHex(t, "20465160"),
				AppIv:  mustHex(t, "667a1952"),
			},
			wire:      mustHex(t, "050032c6d6df40de09a3d9ef00b81659d8fa1e5e76b59ea3"),
			plaintext: mustHex(t, "0a2001000708010001010000a03738392c31"),
			device:    mustHex(t, "050043c9569728ff4f1747466101f0fbf1fd86df42bfc607"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			decryptedText, err := DecryptCMTP(tc.keys, tc.wire)
			if err != nil {
				t.Errorf("decryption error: %v", err)
			}

			if !slices.Equal(decryptedText, tc.plaintext) {
				t.Errorf("decrypted text: %x\nmust: %x", decryptedText, tc.plaintext)
			}

			encryptedText, err := EncryptForDevice(*tc.keys, 5, tc.plaintext)
			if err != nil {
				t.Errorf("encryption error: %v", err)
			}
			if !slices.Equal(encryptedText, tc.device) {
				t.Errorf("encrypted text: %x\nmust: %x", encryptedText, tc.plaintext)
			}
		})
	}

}

func TestRoundTrip(t *testing.T) {
	cases := []struct {
		name      string
		token     []byte
		appRand   []byte
		devRand   []byte
		plaintext []byte
	}{
		{
			name:      "random",
			token:     mustHex(t, "0102030405060708090a0b0c"),
			appRand:   mustHex(t, "101112131415161718191a1b1c1d1e1f"),
			devRand:   mustHex(t, "202122232425262728292a2b2c2d2e2f"),
			plaintext: mustHex(t, "0a2001000708010001010000a03738392c31"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			k := DeriveLoginKeys(tc.token, tc.appRand, tc.devRand)
			swapped := &SessionKeys{
				DevKey: k.AppKey,
				DevIv:  k.AppIv,
				AppKey: k.DevKey,
				AppIv:  k.DevIv,
			}

			wire, _ := EncryptForDevice(*k, 7, tc.plaintext)
			got, err := DecryptCMTP(swapped, wire)

			if err != nil || !bytes.Equal(got, tc.plaintext) {
				t.Errorf("expected text: %x\ngot: %x", tc.plaintext, got)
			}
		})
	}
}

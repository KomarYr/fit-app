package scale

import (
	"encoding/hex"
	"slices"
	"testing"
)

func MustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestFeed(t *testing.T) {
	end1 := MustHex(t, "050032c6d6df40de09a3d9ef00b81659d8fa")
	end2 := MustHex(t, "1e5e76b59ea3")
	cases := []struct {
		name      string
		header    []byte
		frame1    []byte
		frame2    []byte
		plaintext []byte
		keys      *sessionKeys
	}{
		{
			name:      "synthetic keys",
			header:    []byte{0x00, 0x00, 0x00, 0x00, 0x02, 0x00},
			frame1:    slices.Concat([]byte{0x01, 0x00}, end1),
			frame2:    slices.Concat([]byte{0x02, 0x00}, end2),
			plaintext: MustHex(t, "0a2001000708010001010000a03738392c31"),
			keys: &sessionKeys{
				DevKey: MustHex(t, "13b1bdd213cff480dcb1cb2e06a19756"),
				AppKey: MustHex(t, "d0eaa58419c2cec8d7bbc7d35eecd3dc"),
				DevIv:  MustHex(t, "20465160"),
				AppIv:  MustHex(t, "667a1952"),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := reassembler{}
			reply, full := r.Feed(tc.header)
			if !slices.Equal(reply, rcvRdy) || full != nil {
				t.Errorf("expect reply: %# x, got: %# x\nexpect full: %#v, got: %#v", rcvRdy, reply, []byte(nil), full)
			}
			r.Feed(tc.frame1)
			rep, fu := r.Feed(tc.frame2)
			//fmt.Printf("%x\n", fu)
			if !slices.Equal(rcvOk, rep) {
				t.Errorf("expect reply: %# x, got: %# x\ngot full: %x", rcvRdy, rep, fu)
			}
			decrypted, err := decryptCMTP(tc.keys, fu)
			if err != nil {
				t.Fatalf("decryption error %v", err)
			}
			if !slices.Equal(decrypted, tc.plaintext) {
				t.Errorf("plaintext must be: %x, decrypted: %x", tc.plaintext, decrypted)
			}
		})

	}
}

// SPDX-License-Identifier: MIT

package pushcrypto

import (
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
)

// vectorFile is the relay's test vector file (testdata/v1.json, copied from
// wilco-push testvectors/v1.json). The vectors carry the relay's original
// app payloads: opening them checks the crypto, not Correspondent's fields.
type vectorFile struct {
	Spec  int `json:"spec"`
	Suite struct {
		KEM  int `json:"kem"`
		KDF  int `json:"kdf"`
		AEAD int `json:"aead"`
	} `json:"suite"`
	Info    string `json:"info"`
	Vectors []struct {
		Name      string   `json:"name"`
		Valid     bool     `json:"valid"`
		Why       string   `json:"why"`
		SK        string   `json:"sk"`
		PK        string   `json:"pk"`
		KID       string   `json:"kid"`
		Envelope  Envelope `json:"envelope"`
		Plaintext string   `json:"plaintext"`
	} `json:"vectors"`
}

// TestVectors opens every valid vector to its exact plaintext and refuses
// every invalid one.
func TestVectors(t *testing.T) {
	b, err := os.ReadFile("testdata/v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var f vectorFile
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	if f.Spec != Version || f.Info != Info || f.Suite.KEM != KEMID || f.Suite.KDF != KDFID || f.Suite.AEAD != AEADID {
		t.Fatalf("suite/info: %+v %q", f.Suite, f.Info)
	}
	valid, invalid := 0, 0
	for _, v := range f.Vectors {
		skRaw, _ := base64.StdEncoding.DecodeString(v.SK)
		priv, err := ecdh.X25519().NewPrivateKey(skRaw)
		if err != nil {
			t.Fatalf("%s: sk: %v", v.Name, err)
		}
		pkRaw, _ := base64.StdEncoding.DecodeString(v.PK)
		if base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes()) != v.PK || KeyID(pkRaw) != v.KID {
			t.Fatalf("%s: pk or kid mismatch", v.Name)
		}
		pt, err := Open(priv, v.Envelope)
		if v.Valid {
			valid++
			if err != nil || string(pt) != v.Plaintext {
				t.Errorf("%s: open = %q, %v", v.Name, pt, err)
			}
			if len(pt) > MaxPlaintext {
				t.Errorf("%s: plaintext over the limit", v.Name)
			}
		} else {
			invalid++
			if err == nil {
				t.Errorf("%s: invalid vector (%s) opened", v.Name, v.Why)
			}
		}
	}
	if valid < 5 || invalid < 4 {
		t.Fatalf("valid=%d invalid=%d", valid, invalid)
	}
}

package webpush

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The example of RFC 8291, appendix A.
var example = Subscription{
	Endpoint: "https://fcm.googleapis.com/fcm/send/secret-part",
	P256DH:   "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
	Auth:     "BTBZMqHH6r4Tts7J_aSIgg",
}

func TestEncryptsAsInTheRFC(t *testing.T) {
	raw, _ := b64.DecodeString("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw")
	local, err := ecdh.P256().NewPrivateKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	salt, _ := b64.DecodeString("DGv6ra1nlYgDCS1FRnbzlw")
	got, err := encrypt(example, []byte("When I grow up, I want to be a watermelon"), local, salt)
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if b64.EncodeToString(got) != want {
		t.Fatalf("got  %s\nwant %s", b64.EncodeToString(got), want)
	}
}

func TestOnlyPushServices(t *testing.T) {
	for url, ok := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/x":                   true,
		"https://updates.push.services.mozilla.com/wpush/v2/x":    true,
		"https://web.push.apple.com/x":                            true,
		"https://wns2-par02p.notify.windows.com/w/?token=x":       true,
		"http://fcm.googleapis.com/x":                             false,
		"https://fcm.googleapis.com:8443/x":                       false,
		"https://fcm.googleapis.com@10.0.0.1/x":                   false,
		"https://evilfcm.googleapis.com/x":                        false,
		"https://fcm.googleapis.com.example.com/x":                false,
		"https://127.0.0.1/x":                                     false,
		"https://push.apple.com.internal/x":                       false,
		"":                                                        false,
		"https://web.push.apple.com/" + strings.Repeat("x", 2000): false,
	} {
		s := example
		if s.Endpoint = url; (s.Check() == nil) != ok {
			t.Errorf("%q: %v", url, s.Check())
		}
	}
	for _, s := range []Subscription{{example.Endpoint, "AAAA", example.Auth}, {example.Endpoint, example.P256DH, "AAAA"}} {
		if s.Check() == nil {
			t.Errorf("took %+v", s)
		}
	}
}

type answer func(*http.Request) (*http.Response, error)

func (f answer) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSend(t *testing.T) {
	k, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	p, err := k.Private()
	if err != nil {
		t.Fatal(err)
	}
	if k, err = ParseKey(p); err != nil {
		t.Fatal(err)
	}
	status, calls := 201, 0
	var fail error
	c := Sender{Transport: answer(func(r *http.Request) (*http.Response, error) {
		calls++
		if fail != nil {
			return nil, fail
		}
		if r.Header.Get("TTL") != "60" || r.Header.Get("Urgency") != "high" || len(r.Header.Get("Topic")) != 32 || r.Header.Get("Content-Encoding") != "aes128gcm" {
			t.Errorf("headers %v", r.Header)
		}
		verify(t, k, r.Header.Get("Authorization"))
		return &http.Response{StatusCode: status, Header: http.Header{"Location": {"https://127.0.0.1/"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	send := func() error {
		return c.Send(context.Background(), k, example, Message{Body: []byte("hi"), Topic: "s1", Urgent: true, TTL: time.Minute})
	}
	if err := send(); err != nil {
		t.Fatal(err)
	}
	if status = 410; !errors.Is(send(), ErrGone) {
		t.Fatal("410 is not gone")
	}
	calls = 0
	if status = 307; send() == nil || calls != 1 {
		t.Fatal("followed a redirect")
	}
	fail = errors.New("no route")
	if err := send(); err == nil || strings.Contains(err.Error(), "secret-part") {
		t.Fatalf("the error shows the endpoint: %v", err)
	}
}

func verify(t *testing.T, k Key, h string) {
	t.Helper()
	token, pub, _ := strings.Cut(strings.TrimPrefix(h, "vapid t="), ", k=")
	if want, _ := k.Public(); pub != want {
		t.Errorf("key %q", pub)
	}
	parts := strings.Split(token, ".")
	sig, _ := b64.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(&k.priv.PublicKey, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Error("bad signature")
	}
	var claims struct {
		Aud, Sub string
		Exp      int64
	}
	b, _ := b64.DecodeString(parts[1])
	_ = json.Unmarshal(b, &claims)
	if left := time.Until(time.Unix(claims.Exp, 0)); claims.Aud != "https://fcm.googleapis.com" || claims.Sub == "" || left <= 0 || left > 24*time.Hour {
		t.Errorf("claims %s", b)
	}
}

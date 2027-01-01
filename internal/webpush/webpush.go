// Package webpush sends notifications to browsers that are not open, through
// the push service of each browser's maker (RFC 8030). The message is
// encrypted for the browser (RFC 8291), so that service sees only when a
// message comes and how long it is, and is signed with Cot's key (RFC 8292).
package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// services are where browsers get their messages from. A browser names the
// address itself, so cotd sends to no other host: it could be one that only
// cotd can reach.
var services = []string{"fcm.googleapis.com", ".push.services.mozilla.com", ".push.apple.com", ".notify.windows.com"}

// contact is who a push service can turn to. Apple wants one; it says nothing
// about this Cot.
const contact = "https://github.com/sugetek/cot"

// MaxMessage is the most bytes of a message that every service takes.
const MaxMessage = 3000

// ErrGone means that the browser no longer takes messages at this address.
var ErrGone = errors.New("the browser no longer takes notifications")

var b64 = base64.RawURLEncoding

// Subscription is where and how one browser takes messages. The endpoint is a
// secret: who has it may send to it.
type Subscription struct {
	Endpoint string
	P256DH   string // the browser's public key
	Auth     string // a secret that it shares with cotd
}

// Service returns the host of the push service, for logs.
func (s Subscription) Service() string {
	u, err := url.Parse(s.Endpoint)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// Apple reports whether the browser takes back its permission when a message
// shows nothing.
func (s Subscription) Apple() bool { return strings.HasSuffix(s.Service(), ".push.apple.com") }

// Check returns why a subscription cannot be one of a browser.
func (s Subscription) Check() error {
	u, err := url.Parse(s.Endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || len(s.Endpoint) > 2000 {
		return errors.New("not the address of a push service")
	}
	known := false
	for _, h := range services {
		known = known || u.Host == h || h[0] == '.' && strings.HasSuffix(u.Host, h)
	}
	if !known {
		return errors.New("Cot does not know this browser's push service")
	}
	_, _, err = s.keys()
	return err
}

func (s Subscription) keys() (*ecdh.PublicKey, []byte, error) {
	pub, err := b64.DecodeString(strings.TrimRight(s.P256DH, "="))
	if err != nil {
		return nil, nil, errors.New("bad browser key")
	}
	auth, err := b64.DecodeString(strings.TrimRight(s.Auth, "="))
	if err != nil || len(auth) != 16 {
		return nil, nil, errors.New("bad browser secret")
	}
	k, err := ecdh.P256().NewPublicKey(pub)
	if err != nil {
		return nil, nil, errors.New("bad browser key")
	}
	return k, auth, nil
}

// Key identifies this Cot to push services. Browsers take messages only from
// the key that they were given.
type Key struct{ priv *ecdsa.PrivateKey }

// NewKey makes a key.
func NewKey() (Key, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	return Key{k}, err
}

// ParseKey reads what String returned.
func ParseKey(s string) (Key, error) {
	b, err := b64.DecodeString(s)
	if err != nil {
		return Key{}, errors.New("bad push key")
	}
	k, err := x509.ParseECPrivateKey(b)
	if err != nil || k.Curve != elliptic.P256() {
		return Key{}, errors.New("bad push key")
	}
	return Key{k}, nil
}

// Private returns the key for storage.
func (k Key) Private() (string, error) {
	b, err := x509.MarshalECPrivateKey(k.priv)
	return b64.EncodeToString(b), err
}

// Public returns the key as browsers want it.
func (k Key) Public() (string, error) {
	p, err := k.priv.PublicKey.ECDH()
	if err != nil {
		return "", err
	}
	return b64.EncodeToString(p.Bytes()), nil
}

// authorization signs that Cot sends to this service, for the next hours.
func (k Key) authorization(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{"aud": u.Scheme + "://" + u.Host, "exp": time.Now().Add(12 * time.Hour).Unix(), "sub": contact})
	if err != nil {
		return "", err
	}
	token := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(token))
	r, s, err := ecdsa.Sign(rand.Reader, k.priv, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	pub, err := k.Public()
	return "vapid t=" + token + "." + b64.EncodeToString(sig) + ", k=" + pub, err
}

// Message is what a browser gets.
type Message struct {
	Body []byte
	// Topic replaces an older message with the same one that the browser has
	// not got yet, such as while the phone is off.
	Topic  string
	Urgent bool
	TTL    time.Duration
}

// Sender sends messages. The zero value is ready to use.
type Sender struct {
	Transport http.RoundTripper // replaces the network in tests
}

// Send hands a message to the browser's push service. Errors never hold the
// endpoint.
func (c Sender) Send(ctx context.Context, k Key, to Subscription, m Message) error {
	if err := to.Check(); err != nil {
		return err
	}
	local, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	body, err := encrypt(to, m.Body, local, salt)
	if err != nil {
		return err
	}
	auth, err := k.authorization(to.Endpoint)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, to.Endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("bad address of a push service")
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", fmt.Sprint(int(m.TTL.Seconds())))
	if m.Urgent {
		req.Header.Set("Urgency", "high")
	}
	if m.Topic != "" {
		sum := sha256.Sum256([]byte(m.Topic))
		req.Header.Set("Topic", b64.EncodeToString(sum[:24])) // 32 characters, the most it may have
	}
	// A redirect could lead to a host that is not a push service.
	hc := &http.Client{Transport: c.Transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // without the address
		}
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
	switch {
	case res.StatusCode == http.StatusNotFound, res.StatusCode == http.StatusGone:
		return ErrGone
	case res.StatusCode/100 != 2:
		return fmt.Errorf("the push service answered HTTP %d", res.StatusCode)
	}
	return nil
}

// encrypt makes the one record of an aes128gcm body (RFC 8188).
func encrypt(to Subscription, text []byte, local *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(text) > MaxMessage {
		return nil, errors.New("the notification is too long")
	}
	remote, auth, err := to.keys()
	if err != nil {
		return nil, err
	}
	shared, err := local.ECDH(remote)
	if err != nil {
		return nil, err
	}
	pub := local.PublicKey().Bytes()
	ikm, err := hkdf.Key(sha256.New, shared, auth, "WebPush: info\x00"+string(remote.Bytes())+string(pub), 32)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	out := append([]byte{}, salt...)
	out = binary.BigEndian.AppendUint32(out, 4096)
	out = append(out, byte(len(pub)))
	out = append(out, pub...)
	return gcm.Seal(out, nonce, append(append([]byte{}, text...), 2), nil), nil
}

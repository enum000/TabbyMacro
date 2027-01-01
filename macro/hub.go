package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// Связь с сервером Tabby Macro. Адрес и ключ сервера вписываются при сборке, см. build.sh:
// программа верит только серверу с этим ключом, поэтому подставить свой нельзя.
var hubAddr, hubKey string

// Hub — запросы к серверу.
type Hub struct {
	url    string
	key    *ecdsa.PublicKey
	http   *http.Client // обычные запросы
	stream *http.Client // долгое соединение, по которому приходят новости
	door   string       // слово, без которого сервер молчит
	device string
	token  string
}

// hubError — отказ сервера. Code: login, norole, nomember, version, discord и другие.
type hubError struct {
	Status int
	Code   string `json:"code"`
	Text   string `json:"error"`
}

func (h hubError) Error() string { return h.Text }

// errNoHub: сборка создателя, сервера у неё нет.
var errNoHub = errors.New("сервер ещё не подключён, каталог заработает позже")

var errNoLink = errors.New("нет связи с сервером Tabby Macro. Проверь интернет или включи VPN")

func newHub(addr, key string) (*Hub, error) {
	key, door, _ := strings.Cut(key, ".")
	b, err := base64.StdEncoding.DecodeString(key)
	if err != nil || addr == "" {
		return nil, errors.New("программа собрана без адреса сервера")
	}
	pub, err := x509.ParsePKIXPublicKey(b)
	if err != nil {
		return nil, err
	}
	k, ok := pub.(*ecdsa.PublicKey)
	if !ok {
		return nil, errors.New("ключ сервера не подходит")
	}
	conf := &tls.Config{MinVersion: tls.VersionTLS13, ServerName: "localhost", InsecureSkipVerify: true, // вместо проверки имени сверяется сам ключ
		VerifyConnection: func(c tls.ConnectionState) error {
			if len(c.PeerCertificates) == 0 || !k.Equal(c.PeerCertificates[0].PublicKey) {
				return errors.New("это не сервер Tabby Macro")
			}
			return nil
		}}
	tr := &http.Transport{TLSClientConfig: conf, ForceAttemptHTTP2: true, IdleConnTimeout: 90 * time.Second, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 40 * time.Second}
	// Каждый запрос идёт по новому соединению: старое у людей за фильтрами провайдера замирает после первых 16 КБ.
	once := tr.Clone()
	once.DisableKeepAlives = true
	return &Hub{url: "https://" + addr + "/v1/", key: k, door: door, http: &http.Client{Transport: once, Timeout: 45 * time.Second}, stream: &http.Client{Transport: tr.Clone()}}, nil
}

func (h *Hub) request(ctx context.Context, method, path string, body io.Reader) *http.Request {
	r, _ := http.NewRequestWithContext(ctx, method, h.url+path, body)
	r.Header.Set("X-Version", version)
	if path == "kit" {
		r.Header.Set("X-Version", kitVersion)
		if len(kitBox) > 0 {
			r.Header.Set("X-Version", boxVersion)
		}
	}
	r.Header.Set("X-Door", h.door)
	r.Header.Set("X-Device", h.device)
	if h.token != "" {
		r.Header.Set("Authorization", "Bearer "+h.token)
	}
	return r
}

func (h *Hub) fails(res *http.Response) error {
	if res.StatusCode == 200 {
		return nil
	}
	e := hubError{Status: res.StatusCode}
	json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&e)
	if e.Text == "" {
		return errNoLink
	}
	return e
}

// post отправляет запрос. to — куда разобрать ответ: *[]byte получит его как есть.
func (h *Hub) post(path string, v, to any) error {
	if h.http == nil {
		return errNoHub
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	res, err := h.http.Do(h.request(context.Background(), "POST", path, bytes.NewReader(b)))
	if err != nil {
		return errNoLink
	}
	defer res.Body.Close()
	if err := h.fails(res); err != nil {
		return err
	}
	b, err = io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return errNoLink
	}
	switch p := to.(type) {
	case nil:
		return nil
	case *[]byte:
		*p = b
		return nil
	}
	if json.Unmarshal(b, to) != nil {
		return errNoLink
	}
	return nil
}

type hubNews struct {
	Rev  int    `json:"rev"`
	Kind string `json:"kind"`
	Text string `json:"text"`
	Code string `json:"code"`
	Err  string `json:"error"`
}

// listen получает новости, пока соединение живо. Сервер подаёт голос каждые полминуты: тишина значит, что связь пропала.
func (h *Hub) listen(ctx context.Context, f func(hubNews)) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	res, err := h.stream.Do(h.request(ctx, "GET", "live", nil))
	if err != nil {
		return errNoLink
	}
	defer res.Body.Close()
	if err := h.fails(res); err != nil {
		return err
	}
	quiet := time.AfterFunc(75*time.Second, stop)
	defer quiet.Stop()
	lines := bufio.NewScanner(res.Body)
	for lines.Scan() {
		quiet.Reset(75 * time.Second)
		data, ok := strings.CutPrefix(lines.Text(), "data: ")
		if !ok {
			continue
		}
		var n hubNews
		if json.Unmarshal([]byte(data), &n) != nil {
			continue
		}
		if n.Code != "" {
			return hubError{Status: 403, Code: n.Code, Text: n.Err}
		}
		f(n)
	}
	return errNoLink
}

// Rank — роли человека: Tester, Paths Recorder и создатель.
type Rank struct {
	Tester bool `json:"tester"`
	Mapper bool `json:"mapper"`
	Owner  bool `json:"owner"`
}

type Me struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Avatar string `json:"avatar"`
	Rank   Rank   `json:"rank"`
}

type ticket struct {
	User   string `json:"user"`
	Name   string `json:"name"`
	Rank   Rank   `json:"rank"`
	Device string `json:"device"`
	Build  string `json:"build"`
	Until  int64  `json:"until"`
}

// open проверяет пропуск: подпись сервера, компьютер, версию и срок.
func (h *Hub) open(s string, now time.Time) (t ticket, ok bool) {
	a, b, _ := strings.Cut(s, ".")
	body, e1 := base64.RawURLEncoding.DecodeString(a)
	sig, e2 := base64.RawURLEncoding.DecodeString(b)
	sum := sha256.Sum256(body)
	if e1 != nil || e2 != nil || !ecdsa.VerifyASN1(h.key, sum[:], sig) || json.Unmarshal(body, &t) != nil {
		return t, false
	}
	return t, t.Device == h.device && t.Build == version && now.Unix() < t.Until
}

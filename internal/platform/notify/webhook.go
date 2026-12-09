package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Sign is the X-Rsg-Signature value: HMAC-SHA256 of "<timestamp>.<body>".
func Sign(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// post sends one signed webhook. Redirects are not followed and the
// receiver's body is never reported (it would make Test a way to read
// internal URLs).
func (s *Service) post(ctx context.Context, c Channel, id int64, typ string, created time.Time, payload json.RawMessage) (int, error) {
	body, err := json.Marshal(struct {
		ID        int64           `json:"id"`
		Event     string          `json:"event"`
		CreatedAt time.Time       `json:"created_at"`
		Data      json.RawMessage `json:"data"`
	}{id, typ, created.UTC(), payload})
	if err != nil {
		return 0, err
	}
	hc, err := s.http()
	if err != nil {
		return 0, err
	}
	client := *hc
	client.Timeout = 10 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "rsg-notify")
	req.Header.Set("X-Rsg-Event", typ)
	req.Header.Set("X-Rsg-Delivery", strconv.FormatInt(id, 10))
	req.Header.Set("X-Rsg-Timestamp", ts)
	req.Header.Set("X-Rsg-Signature", Sign(c.plain, ts, body))
	resp, err := client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // drop "Post <url>:"
		}
		return 0, err
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return resp.StatusCode, fmt.Errorf("receiver answered %s", resp.Status)
	}
	return resp.StatusCode, nil
}

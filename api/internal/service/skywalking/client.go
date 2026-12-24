// Package skywalking reads traces from the GraphQL API of a SkyWalking OAP server.
package skywalking

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

const (
	requestTimeout  = 15 * time.Second
	maxResponseSize = 32 << 20

	// searchWindow is applied on both sides of the log time. BanyanDB only searches the last day when
	// no duration is given. OAP reads the range in its own time zone, a full day also covers that offset.
	searchWindow   = 24 * time.Hour
	durationLayout = "2006-01-02 1504" // the format OAP expects for step MINUTE
)

// debug has to be sent explicitly: the resolver takes a primitive boolean.
const queryTrace = `query queryTrace($traceId: ID!, $duration: Duration) {
  trace: queryTrace(traceId: $traceId, duration: $duration, debug: false) {
    spans {
      traceId segmentId spanId parentSpanId
      refs { traceId parentSegmentId parentSpanId type }
      serviceCode serviceInstanceName startTime endTime endpointName
      type peer component isError layer
      tags { key value }
      logs { time data { key value } }
    }
  }
}`

type Config struct {
	OapURL   string
	Username string
	Password string
}

// Enabled reports whether a usable OAP address is configured
func (c Config) Enabled() bool {
	return c.endpoint() != ""
}

func (c Config) endpoint() string {
	u, err := url.Parse(strings.TrimSpace(c.OapURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	u.RawQuery, u.Fragment = "", ""
	u.Path = strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(u.Path, "/graphql") {
		u.Path += "/graphql"
	}
	return u.String()
}

var httpClient = &http.Client{Timeout: requestTimeout}

// QueryTrace returns every span of the trace, an unknown trace gives an empty list.
// at is a moment close to the trace, normally the time of the log it was opened from.
func QueryTrace(ctx context.Context, conf Config, traceID string, at time.Time) ([]view.TraceSpan, error) {
	endpoint := conf.endpoint()
	if endpoint == "" {
		return nil, errors.New("skywalking oap address is not configured")
	}
	body, err := json.Marshal(map[string]interface{}{
		"query": queryTrace,
		"variables": map[string]interface{}{
			"traceId": traceID,
			"duration": map[string]string{
				"start": at.Add(-searchWindow).Format(durationLayout),
				"end":   at.Add(searchWindow).Format(durationLayout),
				"step":  "MINUTE",
			},
		},
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if conf.Username != "" {
		req.SetBasicAuth(conf.Username, conf.Password)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("skywalking oap returned status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxResponseSize {
		return nil, errors.New("trace is too large")
	}
	var res struct {
		Data struct {
			Trace *struct {
				Spans []view.TraceSpan `json:"spans"`
			} `json:"trace"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err = json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("unexpected skywalking response: %w", err)
	}
	if len(res.Errors) > 0 {
		return nil, fmt.Errorf("skywalking query failed: %s", res.Errors[0].Message)
	}
	if res.Data.Trace == nil || res.Data.Trace.Spans == nil {
		return []view.TraceSpan{}, nil
	}
	return res.Data.Trace.Spans, nil
}

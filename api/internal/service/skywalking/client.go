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
    spans {` + spanFields + `
      tags { key value }
      logs { time data { key value } }
    }
  }
}`

const spanFields = `
      traceId segmentId spanId parentSpanId
      refs { traceId parentSegmentId parentSpanId type }
      serviceCode serviceInstanceName startTime endTime endpointName
      type peer component isError layer`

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
	var res struct {
		Trace *struct {
			Spans []view.TraceSpan `json:"spans"`
		} `json:"trace"`
	}
	err := query(ctx, conf, queryTrace, map[string]interface{}{
		"traceId":  traceID,
		"duration": minuteDuration(at.Add(-searchWindow), at.Add(searchWindow)),
	}, &res)
	if err != nil {
		return nil, err
	}
	if res.Trace == nil || res.Trace.Spans == nil {
		return []view.TraceSpan{}, nil
	}
	return res.Trace.Spans, nil
}

func minuteDuration(start, end time.Time) map[string]string {
	return map[string]string{"start": start.Format(durationLayout), "end": end.Format(durationLayout), "step": "MINUTE"}
}

// query sends one GraphQL request and decodes its data into out
func query(ctx context.Context, conf Config, text string, variables map[string]interface{}, out interface{}) error {
	endpoint := conf.endpoint()
	if endpoint == "" {
		return errors.New("skywalking oap address is not configured")
	}
	body, err := json.Marshal(map[string]interface{}{"query": text, "variables": variables})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if conf.Username != "" {
		req.SetBasicAuth(conf.Username, conf.Password)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("skywalking oap returned status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil {
		return err
	}
	if len(raw) > maxResponseSize {
		return errors.New("the skywalking response is too large")
	}
	var res struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err = json.Unmarshal(raw, &res); err != nil {
		return fmt.Errorf("unexpected skywalking response: %w", err)
	}
	if len(res.Errors) > 0 {
		return fmt.Errorf("skywalking query failed: %s", res.Errors[0].Message)
	}
	if len(res.Data) == 0 {
		return errors.New("the skywalking response has no data")
	}
	if err = json.Unmarshal(res.Data, out); err != nil {
		return fmt.Errorf("unexpected skywalking response: %w", err)
	}
	return nil
}

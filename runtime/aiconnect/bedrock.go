package aiconnect

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// bedrockAdapter calls the Bedrock Runtime InvokeModel API with AWS Signature
// Version 4. Credentials come from the operator (access key, secret, optional
// session token); no ambient AWS credential provider chain is consulted.
//
// Documented limitations: InvokeModel only (no Converse, no event-stream
// response bodies), and the request body is shaped for Anthropic-on-Bedrock or a
// prompt-style model; other model families may need their own body builder.
type bedrockAdapter struct{ wire }

func (a *bedrockAdapter) Protocol() string { return ProtocolBedrock }

func (a *bedrockAdapter) target(p *Profile) (endpoint, region string, err error) {
	endpoint = strings.TrimRight(strings.TrimSpace(p.Endpoint), "/")
	region = strings.TrimSpace(p.Region)

	if endpoint == "" && region != "" {
		endpoint = "https://bedrock-runtime." + region + ".amazonaws.com"
	}
	if endpoint == "" {
		return "", "", fmt.Errorf("%w: set a region or an endpoint for AWS Bedrock", ErrEndpointMissing)
	}
	if region == "" {
		host := hostOf(endpoint)
		const prefix = "bedrock-runtime."
		if strings.HasPrefix(host, prefix) {
			rest := strings.TrimPrefix(host, prefix)
			if dot := strings.Index(rest, "."); dot > 0 {
				region = rest[:dot]
			}
		}
	}
	if region == "" {
		return "", "", fmt.Errorf("%w: AWS region is required (for example us-east-1)", ErrEndpointMissing)
	}
	return endpoint, region, nil
}

func (a *bedrockAdapter) Prepare(_ context.Context, p *Profile, c *Credential) (*Credential, error) {
	if _, _, err := a.target(p); err != nil {
		return nil, err
	}
	if c == nil || c.value(FieldAccessKey) == "" || c.value(FieldSecretKey) == "" {
		return nil, fmt.Errorf("%w: Bedrock needs access_key and secret_key", ErrAuthFailed)
	}
	return c.Clone(), nil
}

func (a *bedrockAdapter) invoke(ctx context.Context, p *Profile, c *Credential, prompt string, maxTokens int) (string, error) {
	endpoint, region, err := a.target(p)
	if err != nil {
		return "", err
	}
	model := strings.TrimSpace(firstNonEmpty(p.Model))
	if model == "" {
		return "", fmt.Errorf("%w: choose a Bedrock model id", ErrInvalidRequest)
	}

	body := map[string]any{"max_tokens": maxTokens}
	if strings.HasPrefix(model, "anthropic.") {
		body["anthropic_version"] = "bedrock-2023-05-31"
		body["messages"] = []any{map[string]any{"role": "user", "content": prompt}}
	} else {
		body["prompt"] = prompt
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return "", err
	}

	target := endpoint + "/model/" + url.PathEscape(model) + "/invoke"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	signAWSRequest(req, payload, awsCredentials{
		AccessKey:    c.value(FieldAccessKey),
		SecretKey:    c.value(FieldSecretKey),
		SessionToken: c.value(FieldSessionToken),
	}, region, "bedrock", nowUTC())

	resp, err := a.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return "", &statusError{Code: resp.StatusCode, Detail: string(data), kind: classifyStatus(resp.StatusCode)}
	}
	return parseBedrockText(data), nil
}

func parseBedrockText(data []byte) string {
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return ""
	}
	if content, ok := out["content"].([]any); ok {
		var parts []string
		for _, block := range content {
			if m, ok := block.(map[string]any); ok {
				if text, ok := m["text"].(string); ok {
					parts = append(parts, text)
				}
			}
		}
		return strings.Join(parts, "")
	}
	for _, key := range []string{"outputText", "generation", "completion"} {
		if text, ok := out[key].(string); ok && text != "" {
			return text
		}
	}
	if completions, ok := out["completions"].([]any); ok && len(completions) > 0 {
		if first, ok := completions[0].(map[string]any); ok {
			if d, ok := first["data"].(map[string]any); ok {
				if text, ok := d["text"].(string); ok {
					return text
				}
			}
		}
	}
	return ""
}

func (a *bedrockAdapter) Probe(ctx context.Context, p *Profile, c *Credential) (*Discovery, error) {
	if _, err := a.invoke(ctx, p, c, "ping", 16); err != nil {
		return nil, err
	}
	return &Discovery{Models: []string{p.Model}}, nil
}

func (a *bedrockAdapter) Verify(ctx context.Context, p *Profile, c *Credential) (*Verification, error) {
	start := nowUTC()
	ver := &Verification{At: start, Tested: []string{"invoke"}}
	text, err := a.invoke(ctx, p, c, "Reply with the single word: ready", 32)
	if err != nil {
		return nil, err
	}
	ver.LatencyMS = nowUTC().Sub(start).Milliseconds()
	ver.Model = p.Model
	ver.Sample = truncate(strings.TrimSpace(text), 120)
	if ver.Sample == "" {
		ver.Failed = append(ver.Failed, "invoke")
	}
	return ver, nil
}

func (a *bedrockAdapter) Execute(ctx context.Context, p *Profile, c *Credential, req Request) (*Response, error) {
	// Bedrock InvokeModel is not OpenAI-shaped, so a structured-output request
	// cannot be honoured faithfully.
	if req.ResponseFormat != nil && req.ResponseFormat.Type != "" && req.ResponseFormat.Type != "text" {
		return nil, fmt.Errorf("%w: structured output is not implemented for Bedrock InvokeModel", ErrUnsupported)
	}
	if len(req.Images) > 0 {
		return nil, fmt.Errorf("%w: multimodal input is not implemented for Bedrock InvokeModel", ErrUnsupported)
	}
	text, err := a.invoke(ctx, p, c, req.Prompt, maxTokens(req, 512))
	if err != nil {
		return nil, err
	}
	return &Response{Text: text, Model: p.Model}, nil
}

func (a *bedrockAdapter) Stream(context.Context, *Profile, *Credential, Request, func(Delta) error) error {
	return fmt.Errorf("%w: Bedrock InvokeModelWithResponseStream is not implemented", ErrUnsupported)
}

// ---------------------------------------------------------------- AWS SigV4

type awsCredentials struct {
	AccessKey    string
	SecretKey    string
	SessionToken string
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

// signAWSRequest adds the SigV4 headers for a JSON POST. The signed header set is
// content-type, host, x-amz-content-sha256, x-amz-date and, when present, the
// session token.
func signAWSRequest(req *http.Request, payload []byte, creds awsCredentials, region, service string, now time.Time) {
	now = now.UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := sha256Hex(payload)

	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	if creds.SessionToken != "" {
		req.Header.Set("X-Amz-Security-Token", creds.SessionToken)
	}

	canonicalHeaders := "content-type:" + strings.TrimSpace(req.Header.Get("Content-Type")) + "\n" +
		"host:" + req.URL.Host + "\n" +
		"x-amz-content-sha256:" + payloadHash + "\n" +
		"x-amz-date:" + amzDate + "\n"
	signedHeaders := "content-type;host;x-amz-content-sha256;x-amz-date"
	if creds.SessionToken != "" {
		canonicalHeaders += "x-amz-security-token:" + creds.SessionToken + "\n"
		signedHeaders += ";x-amz-security-token"
	}

	canonicalRequest := strings.Join([]string{
		req.Method,
		req.URL.EscapedPath(),
		req.URL.Query().Encode(),
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	scope := dateStamp + "/" + region + "/" + service + "/aws4_request"
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + sha256Hex([]byte(canonicalRequest))

	kDate := hmacSHA256([]byte("AWS4"+creds.SecretKey), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		creds.AccessKey, scope, signedHeaders, signature))
}

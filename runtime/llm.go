package runtime

import (
	"bytes"
	"encoding/json"
	"net/http"
)

type Req struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
}

type Res struct {
	Response string `json:"response"`
}

func Call(model, prompt string) string {

	req := Req{Model: model, Prompt: prompt}
	b, _ := json.Marshal(req)

	resp, err := http.Post(
		"http://localhost:11434/api/generate",
		"application/json",
		bytes.NewBuffer(b),
	)

	if err != nil {
		return model + ": offline"
	}
	defer resp.Body.Close()

	var out Res
	json.NewDecoder(resp.Body).Decode(&out)
	return out.Response
}

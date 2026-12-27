package gateway

import (
	"strings"

	"github.com/tidwall/gjson"

	"github.com/DamonZS/Jianmu/internal/hindsight"
)

func (rs *realtimeSession) recallText(kind string, body []byte) []byte {
	if hindsightAccess() == nil && !hindsight.Enabled() {
		return body
	}
	items := []gjson.Result{gjson.GetBytes(body, "item")}
	if kind == "response.create" {
		items = gjson.GetBytes(body, "response.input").Array()
	}
	for index := len(items) - 1; index >= 0; index-- {
		item := items[index]
		if item.Get("role").String() != "user" {
			continue
		}
		for _, part := range item.Get("content").Array() {
			value := part.Get("text")
			if part.Get("type").String() != "input_text" || value.String() == "" {
				continue
			}
			block, write := hindsightPrompt(rs.r, value.String())
			rs.mu.Lock()
			rs.remember = write
			rs.mu.Unlock()
			if block != "" {
				return spliced(body, value, noteQuoted(block+"\n\n"+value.String()))
			}
			return body
		}
	}
	return body
}

func (rs *realtimeSession) retainText(body []byte) {
	rs.mu.Lock()
	write := rs.remember
	rs.remember = nil
	rs.mu.Unlock()
	if write == nil || gjson.GetBytes(body, "response.status").String() != "completed" {
		return
	}
	var reply []string
	for _, item := range gjson.GetBytes(body, "response.output").Array() {
		if item.Get("role").String() != "assistant" {
			continue
		}
		for _, part := range item.Get("content").Array() {
			switch part.Get("type").String() {
			case "output_text", "text":
				reply = append(reply, part.Get("text").String())
			case "output_audio", "audio":
				reply = append(reply, part.Get("transcript").String())
			}
		}
	}
	write(strings.Join(reply, "\n"))
}

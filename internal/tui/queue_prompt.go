package tui

import (
	json "github.com/goccy/go-json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/peggco/pegg/internal/agent/attach"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
)

type queuePromptResource struct {
	URI      string `json:"uri,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
	Blob     string `json:"blob,omitempty"`
}

type queuePromptBlock struct {
	Type     string               `json:"type"`
	Text     string               `json:"text,omitempty"`
	Data     string               `json:"data,omitempty"`
	MimeType string               `json:"mimeType,omitempty"`
	URI      string               `json:"uri,omitempty"`
	Name     string               `json:"name,omitempty"`
	Resource *queuePromptResource `json:"resource,omitempty"`
}

func queueFileURI(path string) string {
	if path == "" {
		return ""
	}
	return "file://" + filepath.ToSlash(path)
}

func queueLocalPath(uri string) string {
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return ""
	}
	var path string
	if strings.HasPrefix(uri, "file://") {
		parsed, err := url.Parse(uri)
		if err != nil {
			return ""
		}
		path = parsed.Path
		if path == "" {
			path = parsed.Opaque
		}
		if runtime.GOOS == "windows" && len(path) > 2 && path[0] == '/' && path[2] == ':' {
			path = path[1:]
		}
	} else if filepath.IsAbs(uri) {
		path = uri
	}
	if path == "" {
		return ""
	}
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}

func queueResourceName(uri string) string {
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return ""
	}
	if strings.HasPrefix(uri, "file://") {
		if parsed, err := url.Parse(uri); err == nil && parsed.Path != "" {
			return filepath.Base(parsed.Path)
		}
	}
	if filepath.IsAbs(uri) {
		return filepath.Base(uri)
	}
	return ""
}

func queueItemFromLLM(input string, attachments []llm.Attachment) session.QueueItem {
	item := session.QueueItem{Text: input}
	blocks := make([]queuePromptBlock, 0, len(attachments)+1)
	if strings.TrimSpace(input) != "" {
		blocks = append(blocks, queuePromptBlock{Type: "text", Text: input})
	}
	for _, att := range attachments {
		name := att.FileName
		if name == "" && att.Path != "" {
			name = filepath.Base(att.Path)
		}
		mediaType := att.MediaType
		switch {
		case strings.HasPrefix(mediaType, "image/") && att.Data != "":
			blocks = append(blocks, queuePromptBlock{Type: "image", Name: name, Data: att.Data, MimeType: mediaType})
		case strings.HasPrefix(mediaType, "audio/") && att.Data != "":
			blocks = append(blocks, queuePromptBlock{Type: "audio", Name: name, Data: att.Data, MimeType: mediaType})
		case att.Data != "":
			res := &queuePromptResource{URI: queueFileURI(att.Path), MimeType: mediaType, Blob: att.Data}
			blocks = append(blocks, queuePromptBlock{Type: "resource", Name: name, Resource: res})
		case att.Path != "":
			blocks = append(blocks, queuePromptBlock{Type: "resource_link", Name: name, URI: queueFileURI(att.Path), MimeType: mediaType})
		case att.URL != "":
			blocks = append(blocks, queuePromptBlock{Type: "resource_link", Name: name, URI: att.URL, MimeType: mediaType})
		default:
			continue
		}
		item.Attachments = append(item.Attachments, session.QueueAttachment{
			Name:      name,
			MediaType: mediaType,
			Type:      string(att.Type),
			Path:      att.Path,
			Size:      int(att.Size),
		})
	}
	if len(blocks) > 0 {
		if raw, err := json.Marshal(blocks); err == nil {
			item.Prompt = raw
		}
	}
	return item
}

func queueInputFromItem(item session.QueueItem) (string, []llm.Attachment) {
	if len(item.Prompt) > 0 {
		var blocks []queuePromptBlock
		if err := json.Unmarshal(item.Prompt, &blocks); err == nil && len(blocks) > 0 {
			var parts []string
			var atts []llm.Attachment
			for _, b := range blocks {
				switch b.Type {
				case "text":
					if strings.TrimSpace(b.Text) != "" {
						parts = append(parts, b.Text)
					}
				case "image":
					mediaType := b.MimeType
					if mediaType == "" {
						mediaType = "image/png"
					}
					if att, ok := queueMediaAttachment(b.Name, mediaType, b.Data); ok {
						atts = append(atts, att)
					}
				case "audio":
					mediaType := b.MimeType
					if mediaType == "" {
						mediaType = "audio/webm"
					}
					if att, ok := queueMediaAttachment(b.Name, mediaType, b.Data); ok {
						atts = append(atts, att)
					}
				case "resource":
					if b.Resource == nil {
						continue
					}
					r := b.Resource
					mediaType := r.MimeType
					if mediaType == "" {
						mediaType = b.MimeType
					}
					name := b.Name
					if name == "" {
						name = queueResourceName(r.URI)
					}
					switch {
					case r.Blob != "":
						if att, ok := queueMediaAttachment(name, mediaType, r.Blob); ok {
							if path := queueLocalPath(r.URI); path != "" {
								att.Path = path
							}
							atts = append(atts, att)
						}
					case r.Text != "":
						if name == "" {
							name = attach.NameForMediaType(mediaType)
						}
						if att, err := attach.FromBytesMedia(name, mediaType, []byte(r.Text)); err == nil {
							atts = append(atts, att)
						}
					case r.URI != "":
						if path := queueLocalPath(r.URI); path != "" {
							if att, err := attach.FromPath(path); err == nil {
								atts = append(atts, att)
							}
						}
					}
				case "resource_link":
					path := queueLocalPath(b.URI)
					if path != "" {
						if att, err := attach.FromPath(path); err == nil {
							if b.Name != "" {
								att.FileName = b.Name
							}
							if b.MimeType != "" {
								att.MediaType = b.MimeType
								att.Type = attach.Kind(b.MimeType)
							}
							atts = append(atts, att)
							continue
						}
					}
					if strings.HasPrefix(b.URI, "http://") || strings.HasPrefix(b.URI, "https://") {
						atts = append(atts, llm.Attachment{
							Type:      attach.Kind(b.MimeType),
							MediaType: b.MimeType,
							URL:       b.URI,
							FileName:  b.Name,
						})
					}
				}
			}
			if len(parts) > 0 || len(atts) > 0 {
				return strings.Join(parts, "\n\n"), atts
			}
		}
	}
	if strings.TrimSpace(item.Text) == "" && len(item.Attachments) == 0 {
		return "", nil
	}
	atts := make([]llm.Attachment, 0, len(item.Attachments))
	for _, a := range item.Attachments {
		atts = append(atts, llm.Attachment{
			Type:      attach.Kind(a.MediaType),
			MediaType: a.MediaType,
			Data:      a.Data,
			Path:      a.Path,
			FileName:  a.Name,
			Size:      int64(a.Size),
		})
	}
	return item.Text, atts
}

func queueMediaAttachment(name, mediaType, data string) (llm.Attachment, bool) {
	if strings.TrimSpace(data) == "" {
		return llm.Attachment{}, false
	}
	if mediaType == "" {
		mediaType = "application/octet-stream"
	}
	if name == "" {
		name = attach.NameForMediaType(mediaType)
	}
	att, err := attach.FromBase64Media(name, mediaType, data)
	if err != nil {
		return llm.Attachment{
			Type:      attach.Kind(mediaType),
			MediaType: mediaType,
			Data:      data,
			FileName:  name,
		}, true
	}
	return att, true
}

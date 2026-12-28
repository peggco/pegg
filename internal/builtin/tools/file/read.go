package file

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"mime"
	"path/filepath"
	"strconv"
	"strings"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/agent/prompt"
	"github.com/peggco/pegg/internal/agent/tool"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/vfs"
)

const maxReadImageBytes = 5 << 20

var readImageMediaTypes = map[string]struct{}{
	"image/gif":  {},
	"image/jpeg": {},
	"image/png":  {},
	"image/webp": {},
}

func generateReadToolPrompt() (string, error) {
	sys, err := readToolPromptBuilder().
		Build(prompt.FormatMarkdown)
	if err != nil {
		return "", err
	}
	return sys, nil
}

func readTool(fs *vfs.VFS) tool.Tool {
	prompt, err := generateReadToolPrompt()
	if err != nil {
		panic(fmt.Sprintf("failed to generate read tool prompt: %v", err))
	}

	return tool.NewSpec(
		"read",
		prompt,
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"filePath": map[string]any{
					"type":        "string",
					"description": "The path to the file to read.",
				},
				"offset": map[string]any{
					"type":        "integer",
					"description": "The line number to start reading from (1-based)",
					"minimum":     1,
				},
				"limit": map[string]any{
					"type":        "integer",
					"description": "The number of lines to read (defaults to 2000)",
					"minimum":     0,
				},
			},
			"required": []string{"filePath"},
		},
		func(ctx context.Context, args string) (string, error) {
			var params struct {
				FilePath string `json:"filePath"`
				Offset   int    `json:"offset"`
				Limit    int    `json:"limit"`
			}
			if err := json.Unmarshal([]byte(args), &params); err != nil {
				return "", fmt.Errorf("read: invalid arguments: %w", err)
			}
			if params.FilePath == "" {
				return "", fmt.Errorf("read: filePath is required")
			}

			fi, err := fs.StatCtx(ctx, params.FilePath)
			if err != nil {
				return "", fmt.Errorf("read: %w", err)
			}

			if fi.IsDir {
				result, err := fs.ListRecursiveIgnoreCtx(ctx, params.FilePath, nil)
				if err != nil {
					return "", fmt.Errorf("read: %w", err)
				}
				return formatListResult(result), nil
			}

			if att, out, ok, err := readImageAttachment(ctx, fs, params.FilePath, fi.Size); err != nil {
				return "", err
			} else if ok {
				tool.AddAttachment(ctx, att)
				return out, nil
			}

			offset := params.Offset
			if offset < 1 {
				offset = 1
			}
			limit := params.Limit
			if limit <= 0 {
				limit = 2000
			}

			result, err := fs.ReadRangeCtx(ctx, params.FilePath, offset, limit)
			if err != nil {
				return "", fmt.Errorf("read: %w", err)
			}

			return formatReadOutput(result, offset, limit), nil
		},
	).SetPermissionError(isScopeError)
}

func formatReadOutput(vfsOutput string, offset, limit int) string {
	totalLines := 0
	contentStart := 0
	for start := 0; start <= len(vfsOutput); {
		lineEnd := strings.IndexByte(vfsOutput[start:], '\n')
		var line string
		next := start
		if lineEnd < 0 {
			line = vfsOutput[start:]
			next = len(vfsOutput) + 1
		} else {
			line = vfsOutput[start : start+lineEnd]
			next = start + lineEnd + 1
		}
		if idx := strings.Index(line, "Lines: "); idx >= 0 {
			totalLines = parseLeadingInt(line[idx+len("Lines: "):])
		}
		if line == "---" {
			contentStart = next
			if contentStart > len(vfsOutput) {
				contentStart = len(vfsOutput)
			}
			break
		}
		start = next
	}

	content := strings.TrimRight(vfsOutput[contentStart:], "\n")
	diagnostics := ""
	if idx := findDiagnosticsLine(content); idx >= 0 {
		diagnostics = content[idx:]
		content = strings.TrimRight(content[:idx], "\n")
	}

	shown := 0
	if content != "" {
		shown = strings.Count(content, "\n") + 1
	}

	var b strings.Builder
	b.Grow(len(content) + len(diagnostics) + 96)
	b.WriteString("<file>\n")
	if content != "" {
		b.WriteString(content)
		b.WriteByte('\n')
	}

	endLine := offset + shown - 1
	if totalLines > 0 && endLine < totalLines {
		b.WriteString("\n(File has more lines. Use 'offset' parameter to read beyond line ")
		b.WriteString(strconv.Itoa(endLine))
		b.WriteString(")\n")
	}

	b.WriteString("</file>")

	if diagnostics != "" {
		b.WriteString("\n")
		b.WriteString(diagnostics)
	}

	return b.String()
}

func parseLeadingInt(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func findDiagnosticsLine(content string) int {
	start := 0
	for {
		end := strings.IndexByte(content[start:], '\n')
		var line string
		if end < 0 {
			line = content[start:]
		} else {
			line = content[start : start+end]
		}
		if strings.TrimSpace(line) == "<file_diagnostics>" {
			return start
		}
		if end < 0 {
			return -1
		}
		start += end + 1
	}
}

func readImageAttachment(ctx context.Context, fs *vfs.VFS, path string, size int64) (llm.Attachment, string, bool, error) {
	mediaType := mime.TypeByExtension(strings.ToLower(filepath.Ext(path)))
	if idx := strings.IndexByte(mediaType, ';'); idx >= 0 {
		mediaType = strings.TrimSpace(mediaType[:idx])
	}
	if _, ok := readImageMediaTypes[mediaType]; !ok {
		return llm.Attachment{}, "", false, nil
	}
	if size > maxReadImageBytes {
		return llm.Attachment{}, "", false, fmt.Errorf("read: image %q is too large to attach (%d bytes, max %d)", path, size, maxReadImageBytes)
	}
	data, rel, err := fs.ReadBytesCtx(ctx, path)
	if err != nil {
		return llm.Attachment{}, "", false, fmt.Errorf("read: %w", err)
	}
	detected := detectImageMediaType(data)
	if _, ok := readImageMediaTypes[detected]; !ok {
		return llm.Attachment{}, "", false, nil
	}
	out := fmt.Sprintf("<image>\nPath: %s\nMedia type: %s\nSize: %d bytes\nImage content is attached for visual inspection when the model supports image input.\n</image>", rel, detected, len(data))
	att := llm.Attachment{
		Type:      llm.AttachmentTypeImage,
		MediaType: detected,
		Data:      base64.StdEncoding.EncodeToString(data),
		FileName:  filepath.Base(rel),
		Path:      rel,
	}
	return att, out, true, nil
}

func detectImageMediaType(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		return "image/jpeg"
	case bytes.HasPrefix(data, []byte("GIF87a")), bytes.HasPrefix(data, []byte("GIF89a")):
		return "image/gif"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}

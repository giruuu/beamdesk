package files

import (
	"encoding/json"
	"io"
	"log"
	"os"

	"github.com/pion/webrtc/v4"
)

const chunkSize = 16 * 1024

type ctrlMsg struct {
	Type string  `json:"type"`
	Name string  `json:"name,omitempty"`
	Size int64   `json:"size,omitempty"`
	List []Entry `json:"files,omitempty"`
	Err  string  `json:"error,omitempty"`
}

// AttachDataChannel wires a WebRTC "file" DataChannel to the sandboxed Store.
func AttachDataChannel(dc *webrtc.DataChannel, store *Store) {
	if store == nil {
		return
	}

	var (
		activeFile *os.File
		activeName string
		activePath string
		written    int64
		expected   int64
	)

	resetUpload := func(removePartial bool) {
		if activeFile != nil {
			_ = activeFile.Close()
			activeFile = nil
		}
		if removePartial && activePath != "" {
			_ = os.Remove(activePath)
		}
		activeName = ""
		activePath = ""
		written = 0
		expected = 0
	}

	sendJSON := func(v ctrlMsg) {
		raw, err := json.Marshal(v)
		if err != nil {
			return
		}
		_ = dc.SendText(string(raw))
	}

	dc.OnClose(func() {
		resetUpload(true)
	})

	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		if !msg.IsString {
			if activeFile == nil {
				return
			}
			if written+int64(len(msg.Data)) > MaxFileSizeBytes {
				resetUpload(true)
				sendJSON(ctrlMsg{Type: "file_error", Err: ErrTooLarge.Error()})
				return
			}
			n, err := activeFile.Write(msg.Data)
			written += int64(n)
			if err != nil {
				resetUpload(true)
				sendJSON(ctrlMsg{Type: "file_error", Err: err.Error()})
			}
			return
		}

		var req ctrlMsg
		if err := json.Unmarshal(msg.Data, &req); err != nil {
			sendJSON(ctrlMsg{Type: "file_error", Err: "invalid control message"})
			return
		}

		switch req.Type {
		case "file_start":
			resetUpload(true)
			if req.Size < 0 || req.Size > MaxFileSizeBytes {
				sendJSON(ctrlMsg{Type: "file_error", Err: ErrTooLarge.Error()})
				return
			}
			full, savedName, err := store.UniqueUploadPath(req.Name)
			if err != nil {
				sendJSON(ctrlMsg{Type: "file_error", Err: err.Error()})
				return
			}
			f, err := os.Create(full)
			if err != nil {
				sendJSON(ctrlMsg{Type: "file_error", Err: err.Error()})
				return
			}
			activeFile = f
			activeName = savedName
			activePath = full
			expected = req.Size
			written = 0

		case "file_end":
			if activeFile == nil {
				return
			}
			name := activeName
			_ = activeFile.Close()
			activeFile = nil
			activePath = ""
			activeName = ""
			if expected > 0 && written != expected {
				log.Printf("file upload %q size mismatch: got %d, want %d", name, written, expected)
			} else {
				log.Printf("received file %q (%d bytes)", name, written)
			}
			sendJSON(ctrlMsg{Type: "file_ack", Name: name, Size: written})

		case "list_files":
			list, err := store.List()
			if err != nil {
				sendJSON(ctrlMsg{Type: "file_error", Err: err.Error()})
				return
			}
			sendJSON(ctrlMsg{Type: "file_list", List: list})

		case "get_file":
			target, err := store.SafePath(req.Name)
			if err != nil {
				sendJSON(ctrlMsg{Type: "file_error", Err: err.Error()})
				return
			}
			info, err := os.Stat(target)
			if err != nil || info.IsDir() {
				sendJSON(ctrlMsg{Type: "file_error", Err: "file not found"})
				return
			}
			if info.Size() > MaxFileSizeBytes {
				sendJSON(ctrlMsg{Type: "file_error", Err: ErrTooLarge.Error()})
				return
			}
			f, err := os.Open(target)
			if err != nil {
				sendJSON(ctrlMsg{Type: "file_error", Err: err.Error()})
				return
			}
			defer f.Close()

			sendJSON(ctrlMsg{Type: "dl_start", Name: req.Name, Size: info.Size()})
			buf := make([]byte, chunkSize)
			for {
				n, readErr := f.Read(buf)
				if n > 0 {
					if err := dc.Send(buf[:n]); err != nil {
						return
					}
				}
				if readErr == io.EOF {
					break
				}
				if readErr != nil {
					sendJSON(ctrlMsg{Type: "file_error", Err: readErr.Error()})
					return
				}
			}
			sendJSON(ctrlMsg{Type: "dl_end", Name: req.Name, Size: info.Size()})
		}
	})
}

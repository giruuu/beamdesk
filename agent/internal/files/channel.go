package files

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"sync"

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
		mu         sync.Mutex
		written    int64
		expected   int64
	)

	resetUpload := func() {
		if activeFile != nil {
			store.discardUpload(activeName, activeFile)
			activeFile = nil
		}
		activeName = ""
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
		mu.Lock()
		defer mu.Unlock()
		resetUpload()
	})

	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		mu.Lock()
		defer mu.Unlock()
		if !msg.IsString {
			if activeFile == nil {
				return
			}
			if written+int64(len(msg.Data)) > MaxFileSizeBytes {
				resetUpload()
				sendJSON(ctrlMsg{Type: "file_error", Err: ErrTooLarge.Error()})
				return
			}
			n, err := activeFile.Write(msg.Data)
			written += int64(n)
			if err != nil {
				resetUpload()
				sendJSON(ctrlMsg{Type: "file_error", Err: "file operation failed"})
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
			resetUpload()
			if req.Size < 0 || req.Size > MaxFileSizeBytes {
				sendJSON(ctrlMsg{Type: "file_error", Err: ErrTooLarge.Error()})
				return
			}
			f, savedName, err := store.upload(req.Name, true)
			if err != nil {
				sendJSON(ctrlMsg{Type: "file_error", Err: "cannot create upload"})
				return
			}
			activeFile = f
			activeName = savedName
			expected = req.Size
			written = 0

		case "file_end":
			if activeFile == nil {
				return
			}
			name := activeName
			_ = activeFile.Close()
			activeFile = nil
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
				sendJSON(ctrlMsg{Type: "file_error", Err: "file operation failed"})
				return
			}
			sendJSON(ctrlMsg{Type: "file_list", List: list})

		case "get_file":
			f, size, err := store.openDownload(req.Name)
			if err != nil {
				message := "file not found"
				if errors.Is(err, ErrTooLarge) {
					message = ErrTooLarge.Error()
				}
				sendJSON(ctrlMsg{Type: "file_error", Err: message})
				return
			}
			reader := io.LimitReader(f, size)
			defer f.Close()

			sendJSON(ctrlMsg{Type: "dl_start", Name: req.Name, Size: size})
			buf := make([]byte, chunkSize)
			for {
				n, readErr := reader.Read(buf)
				if n > 0 {
					if err := dc.Send(buf[:n]); err != nil {
						return
					}
				}
				if readErr == io.EOF {
					break
				}
				if readErr != nil {
					sendJSON(ctrlMsg{Type: "file_error", Err: "file read failed"})
					return
				}
			}
			sendJSON(ctrlMsg{Type: "dl_end", Name: req.Name, Size: size})
		}
	})
}

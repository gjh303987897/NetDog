package domain

import (
	"path"
	"strings"
	"time"
)

// TransferDirection is the side a queued transfer writes to.
type TransferDirection string

const (
	TransferUpload   TransferDirection = "upload"
	TransferDownload TransferDirection = "download"
)

// TransferStatus is the lifecycle of a queued transfer.
type TransferStatus string

const (
	TransferQueued   TransferStatus = "queued"
	TransferRunning  TransferStatus = "running"
	TransferDone     TransferStatus = "done"
	TransferFailed   TransferStatus = "failed"
	TransferCanceled TransferStatus = "canceled"
	TransferSkipped  TransferStatus = "skipped"
	TransferPaused   TransferStatus = "paused"
	TransferWaiting  TransferStatus = "waiting for connection"
	TransferConflict TransferStatus = "destination exists"
	TransferReady    TransferStatus = "ready to save"
)

// Transfer is one file copy, possibly part of a directory transfer.
type Transfer struct {
	HostID       string            `json:"hostId,omitempty"`
	Route        string            `json:"route,omitempty"`
	DownloadRoot string            `json:"downloadRoot,omitempty"`
	MobileFile   bool              `json:"mobileFile,omitempty"`
	SourceSize   *int64            `json:"sourceSize,omitempty"`
	SourceTime   time.Time         `json:"sourceTime,omitempty"`
	Alternate    bool              `json:"alternate,omitempty"`
	ID           string            `json:"id"`
	Direction    TransferDirection `json:"direction"`
	LocalPath    string            `json:"localPath"`
	RemotePath   string            `json:"remotePath"`
	Status       TransferStatus    `json:"status"`
	Done         int64             `json:"done"`
	Total        int64             `json:"total"`
	Error        string            `json:"error,omitempty"`
}

// Label names the transferred file.
func (t Transfer) Label() string {
	if t.Direction == TransferUpload {
		return path.Base(strings.ReplaceAll(t.LocalPath, "\\", "/"))
	}
	return path.Base(t.RemotePath)
}

// Fraction is the completed share of the transfer, or 0 when unknown.
func (t Transfer) Fraction() float64 {
	if t.Total <= 0 {
		if t.Status == TransferDone || t.Status == TransferSkipped {
			return 1
		}
		return 0
	}
	value := float64(t.Done) / float64(t.Total)
	if value > 1 {
		return 1
	}
	return value
}

// Active reports whether the transfer can still change on its own.
func (t Transfer) Active() bool {
	return t.Status == TransferQueued || t.Status == TransferRunning || t.Status == TransferWaiting
}

// Retryable reports whether the transfer can be queued again.
func (t Transfer) Retryable() bool {
	return t.Status == TransferFailed || t.Status == TransferCanceled
}

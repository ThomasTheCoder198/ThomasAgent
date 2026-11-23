package config

import (
	"errors"
	"time"
)

// AttachmentConfig bounds chat attachments (M5 R3, R9). The limits mirror contracts/chat-attachment.json and ragx's
// own limits; a drift test in internal/attachment/model reads that file.
type AttachmentConfig struct {
	MaxPerMessage      int           `env:"MAX_PER_MESSAGE"`
	MaxPerConversation int           `env:"MAX_PER_CONVERSATION"`
	MaxFileBytes       int64         `env:"MAX_FILE_BYTES"`
	Retention          time.Duration `env:"RETENTION"`
	PurgeInterval      time.Duration `env:"PURGE_INTERVAL"`
	PurgeBatch         int           `env:"PURGE_BATCH"`
	PurgeTimeout       time.Duration `env:"PURGE_TIMEOUT"`
	// OrphanGrace is how long an attachment may exist without a conversation row before the purge removes it: the
	// conversation row appears with the first message, which may follow the upload by minutes.
	OrphanGrace time.Duration `env:"ORPHAN_GRACE"`
	// ListFetchConcurrency bounds the ragx status reads of one list call.
	ListFetchConcurrency int `env:"LIST_FETCH_CONCURRENCY"`
}

func (c AttachmentConfig) validate() []error {
	var errs []error
	for key, value := range map[string]int64{
		"MAX_PER_MESSAGE":        int64(c.MaxPerMessage),
		"MAX_PER_CONVERSATION":   int64(c.MaxPerConversation),
		"MAX_FILE_BYTES":         c.MaxFileBytes,
		"PURGE_BATCH":            int64(c.PurgeBatch),
		"LIST_FETCH_CONCURRENCY": int64(c.ListFetchConcurrency),
	} {
		if value < 1 {
			errs = append(errs, errors.New("CORE_ATTACHMENT_"+key+" must be >= 1"))
		}
	}
	for key, value := range map[string]time.Duration{
		"RETENTION":      c.Retention,
		"PURGE_INTERVAL": c.PurgeInterval,
		"PURGE_TIMEOUT":  c.PurgeTimeout,
		"ORPHAN_GRACE":   c.OrphanGrace,
	} {
		if value <= 0 {
			errs = append(errs, errors.New("CORE_ATTACHMENT_"+key+" must be > 0"))
		}
	}
	if c.MaxPerMessage > c.MaxPerConversation {
		errs = append(errs, errors.New("CORE_ATTACHMENT_MAX_PER_MESSAGE must be <= CORE_ATTACHMENT_MAX_PER_CONVERSATION"))
	}
	return errs
}

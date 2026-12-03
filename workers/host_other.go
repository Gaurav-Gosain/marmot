//go:build !(marmot_workers && wasip1)

package workers

import "context"

const inWorker = false

func reqRecord(id int32, p *byte, n int32) int32                   { return -1 }
func reqBody(id int32, p *byte, n int32) int32                     { return -1 }
func respStart(id, status int32, hdr *byte, n int32)               {}
func respWrite(id int32, p *byte, n int32)                         {}
func respEnd(id int32)                                             {}
func envGet(name string, p *byte, n int32) int32                   { return -1 }
func kvGet(binding, key string) int32                              { return -1 }
func kvPut(binding, key string, p *byte, n int32, ttl int64) int32 { return -1 }
func kvDelete(binding, key string) int32                           { return -1 }
func fetch(rec *byte, n int32, body *byte, bn int32) int32         { return -1 }
func logLine(s string)                                             {}

func await(ctx context.Context, h int32) ([]byte, error) { return nil, ErrNotWorker }

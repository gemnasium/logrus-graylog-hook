package graylog

import (
	"compress/flate"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// A compressor holds about 800 KB of state; building one per message
// turns every log line into a large allocation.
func TestWriteMessageReusesCompressor(t *testing.T) {
	for _, ct := range []CompressType{CompressGzip, CompressZlib} {
		r, err := NewUDPReader("127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		gw, err := NewWriter(r.Addr())
		if err != nil {
			t.Fatal(err)
		}
		w := gw.(*LowLevelProtocolWriter)
		w.CompressionType = ct
		msg := &Message{Version: "1.0", Host: "h", Short: "hello", Level: 6}

		if err := w.WriteMessage(msg); err != nil {
			t.Fatal(err)
		}
		const n = 50
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for i := 0; i < n; i++ {
			if err := w.WriteMessage(msg); err != nil {
				t.Fatal(err)
			}
		}
		runtime.ReadMemStats(&after)

		runtime.KeepAlive(r)
		perMsg := (after.TotalAlloc - before.TotalAlloc) / n
		if perMsg > 64<<10 {
			t.Errorf("compression %d: %d bytes allocated per message, want under 64 KiB", ct, perMsg)
		}
	}
}

// CompressionType and CompressionLevel are exported and may change between
// messages; the reused compressor must follow them.
func TestWriteMessageFollowsCompressionChanges(t *testing.T) {
	r, err := NewUDPReader("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gw, err := NewWriter(r.Addr())
	if err != nil {
		t.Fatal(err)
	}
	w := gw.(*LowLevelProtocolWriter)

	steps := []struct {
		compression CompressType
		level       int
	}{
		{CompressGzip, flate.BestSpeed},
		{CompressGzip, flate.BestSpeed},
		{CompressGzip, flate.BestCompression},
		{CompressZlib, flate.BestCompression},
		{CompressZlib, flate.BestCompression},
		{NoCompress, flate.BestCompression},
		{CompressGzip, flate.BestSpeed},
		{CompressZlib, flate.NoCompression},
	}
	for i, step := range steps {
		w.CompressionType, w.CompressionLevel = step.compression, step.level
		want := fmt.Sprintf("message %d", i)
		if err := w.WriteMessage(&Message{Version: "1.1", Host: "h", Short: want, Level: 6}); err != nil {
			t.Fatalf("step %d: write: %v", i, err)
		}

		// ReadMessage only decodes gzip and zlib, so read an uncompressed payload raw.
		if step.compression == NoCompress {
			buf := make([]byte, ChunkSize)
			n, err := r.conn.Read(buf)
			if err != nil || !strings.Contains(string(buf[:n]), want) {
				t.Fatalf("step %d: raw payload %q, err %v, want it to contain %q", i, buf[:n], err, want)
			}
			continue
		}

		got, err := r.ReadMessage()
		if err != nil {
			t.Fatalf("step %d: read: %v", i, err)
		}
		if got.Short != want {
			t.Fatalf("step %d: got %q, want %q", i, got.Short, want)
		}
	}
	runtime.KeepAlive(r)
}

func BenchmarkWriteMessageGzip(b *testing.B) {
	r, _ := NewUDPReader("127.0.0.1:0")
	gw, _ := NewWriter(r.Addr())
	msg := &Message{Version: "1.0", Host: "h", Short: "hello", Level: 6}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = gw.(*LowLevelProtocolWriter).WriteMessage(msg)
	}
	runtime.KeepAlive(r)
}

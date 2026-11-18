package filemanager

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/klauspost/compress/zstd"

	"netcatty/internal/domain"
)

func loadFixturePreview(t *testing.T, name, text string) *Preview {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	writeFixture(t, file, text)
	p, err := Local().loadPreview(context.Background(), file, false, domain.FileSortName)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestJSONPreviewsPreserveOrderNumbersDuplicatesAndRawText(t *testing.T) {
	source := `{"z":9007199254740993,"z":1e300,"nested":{"enabled":true,"items":[null,"你好",2]}}`
	p := loadFixturePreview(t, "example.JSON", source)
	if p.Kind != PreviewJSON || p.Text != source || len(p.JSON) != 1 || !strings.Contains(p.Formatted, "\n  \"z\": 9007199254740993") {
		t.Fatalf("JSON preview lost its original or formatted content: %+v", p)
	}
	children := p.JSON[0].Children
	if len(children) != 3 || children[0].Name != `"z"` || children[0].Value != "9007199254740993" ||
		children[1].Name != `"z"` || children[1].Value != "1e300" || children[2].Name != `"nested"` {
		t.Fatal("JSON preview changed property order, duplicate keys or precise numbers")
	}
	items := children[2].Children[1]
	if items.Kind != "array" || len(items.Children) != 3 || items.Children[0].Value != "null" ||
		items.Children[1].Value != `"你好"` || items.Children[2].Name != "[2]" {
		t.Fatalf("nested JSON preview: %+v", items)
	}
	for _, source := range []string{`false`, `null`, `"hello"`, `[]`, `{}`} {
		p := loadFixturePreview(t, "scalar.json", source)
		if len(p.JSON) != 1 || p.Warning != "" || p.Text != source {
			t.Fatalf("valid scalar/empty JSON was rejected: %q", source)
		}
	}
}

func TestJSONPreviewRejectsIncompleteDeepAndExcessiveDataWithoutLosingSource(t *testing.T) {
	for _, source := range []string{
		`{"broken":`, `{} {}`, `{"bad":NaN}`, `{"bad":"\x"}`,
		strings.Repeat("[", PreviewJSONDepth+2) + "1" + strings.Repeat("]", PreviewJSONDepth+2),
		"[" + strings.Repeat("0,", PreviewJSONNodes) + "0]",
		strings.Repeat(" ", PreviewLimit) + `{"outside":true}`,
	} {
		p := loadFixturePreview(t, "broken.json", source)
		if p.Kind != PreviewJSON || len(p.JSON) != 0 || p.Warning == "" || p.Text != source[:min(len(source), PreviewLimit)] {
			t.Fatalf("invalid JSON did not fall back to bounded original text: len=%d, %+v", len(source), p)
		}
	}
}

func TestJSONLinesRecordsLimitsAndIncompleteLastLine(t *testing.T) {
	for _, ext := range []string{"jsonl", "ndjson"} {
		p := loadFixturePreview(t, "events."+ext, "{\"level\":\"info\"}\n\n{\"level\":\"error\",\"id\":9007199254740993}\n")
		if p.Kind != PreviewJSONLines || len(p.JSON) != 2 || p.JSON[1].Name != "[2]" ||
			p.JSON[1].Children[1].Value != "9007199254740993" || p.Warning != "" {
			t.Fatalf("JSON Lines preview: %+v", p)
		}
	}
	p := loadFixturePreview(t, "many.jsonl", strings.Repeat("{\"ok\":true}\n", PreviewTableRows+5))
	if len(p.JSON) != PreviewTableRows || !p.Truncated {
		t.Fatal("JSON Lines record limit was ignored")
	}
	source := "{\"complete\":true}\n{\"partial\":\"" + strings.Repeat("x", PreviewLimit) + "\"}"
	p = loadFixturePreview(t, "partial.jsonl", source)
	if len(p.JSON) != 1 || !p.Truncated || p.Warning != "" || p.JSON[0].Children[0].Name != `"complete"` {
		t.Fatal("a truncated final JSON Lines record hid the complete records")
	}
	p = loadFixturePreview(t, "bad.ndjson", "{\"valid\":true}\nnot json\n")
	if len(p.JSON) != 0 || p.Warning == "" || !strings.Contains(p.Text, "not json") {
		t.Fatal("malformed JSON Lines was silently presented as valid")
	}
}

func TestCSVAndTSVQuotedMultilineRaggedRowsAndLimits(t *testing.T) {
	p := loadFixturePreview(t, "users.CSV", "name,note,count\r\n\"张三\",\"hello, world\",2\r\n李四,\"line one\nline two\",3\r\nshort\r\n")
	if p.Kind != PreviewTable || p.Table == nil || len(p.Table.Rows) != 4 || p.Table.Columns != 3 ||
		p.Table.Rows[1][0] != "张三" || p.Table.Rows[1][1] != "hello, world" ||
		p.Table.Rows[2][1] != "line one\nline two" || len(p.Table.Rows[3]) != 1 {
		t.Fatalf("CSV quoted or ragged fields: %+v", p)
	}
	p = loadFixturePreview(t, "data.tsv", "name\tvalue\n\"a\tb\"\t42\n")
	if p.Table == nil || p.Table.Rows[1][0] != "a\tb" {
		t.Fatal("TSV did not use the tab delimiter")
	}
	p = loadFixturePreview(t, "rows.csv", strings.Repeat("a,b\n", PreviewTableRows+1))
	if p.Table == nil || len(p.Table.Rows) != PreviewTableRows || !p.Truncated {
		t.Fatal("CSV row limit was ignored")
	}
	p = loadFixturePreview(t, "columns.csv", strings.Repeat("a,", PreviewTableColumns+5)+"last\n")
	if p.Table == nil || p.Table.Columns != PreviewTableColumns || !p.Table.ColumnsTruncated {
		t.Fatal("CSV column limit was ignored")
	}
	source := "name,note\ncomplete,yes\npartial,\"" + strings.Repeat("x", PreviewLimit) + "\""
	p = loadFixturePreview(t, "partial.csv", source)
	if p.Table == nil || len(p.Table.Rows) != 2 || !p.Truncated {
		t.Fatal("truncated CSV discarded complete records or showed a partial record")
	}
	p = loadFixturePreview(t, "broken.csv", "name,note\nbad,\"unterminated")
	if p.Table != nil || p.Warning == "" || !strings.Contains(p.Text, "unterminated") {
		t.Fatal("malformed CSV did not fall back to its original text")
	}
	p = loadFixturePreview(t, "empty.csv", "")
	if p.Table == nil || len(p.Table.Rows) != 0 || p.Warning != "" {
		t.Fatal("empty CSV was rejected")
	}
}

func TestLogTailHeadAndRotatedFileNames(t *testing.T) {
	source := "START\n" + strings.Repeat("2026-11-17T10:00:00Z INFO 一条历史日志\n", 8000) + "2026-11-17T10:01:00Z ERROR LATEST\n"
	for _, name := range []string{"server.log", "server.LOG.1", "syslog", "messages"} {
		p := loadFixturePreview(t, name, source)
		if p.Kind != PreviewLog || !p.Tail || !p.Truncated || len(p.Text) > PreviewLimit ||
			!utf8.ValidString(p.Text) || strings.Contains(p.Text, "START") || !strings.HasSuffix(p.Text, "ERROR LATEST\n") {
			t.Fatalf("log suffix: name=%s len=%d preview=%+v", name, len(p.Text), p)
		}
	}
	name := filepath.Join(t.TempDir(), "server.log")
	writeFixture(t, name, source)
	p, err := Local().loadPreviewMode(context.Background(), name, false, domain.FileSortName, true)
	if err != nil || p.Tail || !p.Truncated || !strings.HasPrefix(p.Text, "START\n") || strings.Contains(p.Text, "LATEST") {
		t.Fatal("log beginning mode did not read a bounded prefix")
	}
	p = loadFixturePreview(t, "small.log", "INFO first\nWARN next\n")
	if p.Kind != PreviewLog || p.Truncated || p.Text != "INFO first\nWARN next\n" {
		t.Fatal("small log preview changed its text")
	}
	p = loadFixturePreview(t, "binary.log", "\x00bad")
	if p.Kind != PreviewUnavailable {
		t.Fatal("binary log was treated as text")
	}
}

func archiveFixture(t *testing.T, format string, entries int) []byte {
	t.Helper()
	var out bytes.Buffer
	if format == "zip" {
		writer := zip.NewWriter(&out)
		for i := range entries {
			name := "project/file-" + strconv.Itoa(i) + ".txt"
			if i == 0 {
				name = "project/"
			}
			file, err := writer.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if i > 0 {
				_, _ = file.Write([]byte("contents"))
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		return out.Bytes()
	}
	var target io.Writer = &out
	var compressor io.WriteCloser
	switch format {
	case "tar.gz":
		compressor = gzip.NewWriter(&out)
	case "tar.zst":
		var err error
		compressor, err = zstd.NewWriter(&out, zstd.WithEncoderConcurrency(1))
		if err != nil {
			t.Fatal(err)
		}
	}
	if compressor != nil {
		target = compressor
	}
	writer := tar.NewWriter(target)
	for i := range entries {
		header := &tar.Header{Name: "project/file-" + strconv.Itoa(i) + ".txt", Mode: 0o600, Size: 8}
		if i == 0 {
			header.Name, header.Typeflag, header.Size = "project/", tar.TypeDir, 0
		}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if i > 0 {
			_, _ = writer.Write([]byte("contents"))
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if compressor != nil {
		if err := compressor.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return out.Bytes()
}

func TestArchiveFormatsMetadataEntryBoundsAndCorruptInputs(t *testing.T) {
	for _, format := range []string{"zip", "tar", "tar.gz", "tgz", "tar.zst", "tzst"} {
		t.Run(format, func(t *testing.T) {
			encoder := format
			switch format {
			case "tgz":
				encoder = "tar.gz"
			case "tzst":
				encoder = "tar.zst"
			}
			for _, entries := range []int{0, 4, PreviewArchiveEntries + 1} {
				data := archiveFixture(t, encoder, entries)
				p := loadFixturePreview(t, "package."+format, string(data))
				if p.Kind != PreviewArchive || len(p.Archive) != min(entries, PreviewArchiveEntries) ||
					p.Truncated != (entries > PreviewArchiveEntries) {
					t.Fatalf("archive %s, entries=%d: %+v", format, entries, p)
				}
				if entries > 0 && (p.Archive[0].Kind != "directory" || p.Archive[1].Size != 8) {
					t.Fatal("archive member metadata is incorrect")
				}
			}
			p := loadFixturePreview(t, "broken."+format, "not an archive")
			if p.Kind != PreviewUnavailable || p.Message == "" {
				t.Fatal("corrupt archive was shown as a valid empty listing")
			}
		})
	}
}

// This fixture was made by Python's tarfile and lzma modules, independent of
// the streaming XZ reader used by the preview.
func xzFixture(t *testing.T) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString("/Td6WFoAAATm1rRGAgAhARYAAAB0L+Wj4Cf/AH1dADgciiI0898RqRCMl9BFvCI65qyUws4zPCzlopvSKzEJu5r9IvXI38zw2BppxNW/u9eQuiZ+VNUf3P20UobTDzvJKGvQj4B7jhLhzOsOmXzs+ZJ7kJXW5wXJJH+qa9hDDseqU6YG7XtzCsYZRqm9MiYMpzgcsC/UGpEMFYEAAAAAALNrGaxaeL03AAGZAYBQAABtIrlFscRn+wIAAAAABFla")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestXZArchivePreview(t *testing.T) {
	for _, name := range []string{"package.TAR.XZ", "package.txz"} {
		p := loadFixturePreview(t, name, string(xzFixture(t)))
		if p.Kind != PreviewArchive || p.Format != "tar.xz" || p.Truncated || len(p.Archive) != 3 ||
			p.Archive[0].Kind != "directory" || p.Archive[2].Name != "project/file-2.txt" || p.Archive[2].Size != 8 {
			t.Fatalf("unexpected XZ archive preview: %+v", p)
		}
	}
	p := loadFixturePreview(t, "broken.tar.xz", string(xzFixture(t)[:25]))
	if p.Kind != PreviewUnavailable || p.Message == "" {
		t.Fatal("truncated XZ data was shown as a valid archive")
	}
}

func gzipFixture(t *testing.T, content string) []byte {
	t.Helper()
	var out bytes.Buffer
	writer := gzip.NewWriter(&out)
	if _, err := io.WriteString(writer, content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestCompressedLogPreview(t *testing.T) {
	const sample = "2026-11-18T10:00:00Z ERROR 请求失败\n"
	for _, name := range []string{"server.log.gz", "server.LOG.1.GZ", "syslog.1.gz", "messages-20261118.gz"} {
		p := loadFixturePreview(t, name, string(gzipFixture(t, sample)))
		if p.Kind != PreviewLog || p.Format != "gzip" || p.Tail || p.Truncated || p.Text != sample {
			t.Fatalf("unexpected compressed log preview: %+v", p)
		}
	}
	prefix := sample + strings.Repeat("a", PreviewLimit-len(sample)-1)
	p := loadFixturePreview(t, "large.log.gz", string(gzipFixture(t, prefix+"你好")))
	if p.Kind != PreviewLog || p.Tail || !p.Truncated || p.Text != prefix {
		t.Fatal("compressed log preview did not preserve a bounded UTF-8 prefix")
	}
	for _, data := range []string{"plain text", string(gzipFixture(t, "a\x00b"))} {
		p := loadFixturePreview(t, "broken.log.gz", data)
		if p.Kind != PreviewUnavailable || p.Message == "" {
			t.Fatal("malformed or binary compressed log was displayed as text")
		}
	}
	// Enough empty members to exceed the input budget before producing any text.
	empty := gzipFixture(t, "")
	p = loadFixturePreview(t, "empty.log.gz", strings.Repeat(string(empty), compressedLogReadLimit/len(empty)+1))
	if p.Kind != PreviewUnavailable || !strings.Contains(p.Message, "reading limit") {
		t.Fatal("compressed log ignored its input budget")
	}
}

func TestArchiveListingNeverExtractsOrFollowsMembers(t *testing.T) {
	var out bytes.Buffer
	writer := tar.NewWriter(&out)
	for _, header := range []*tar.Header{
		{Name: "../outside.txt", Size: 4, Mode: 0o600},
		{Name: "shortcut", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
	} {
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if header.Size > 0 {
			_, _ = writer.Write([]byte("text"))
		}
	}
	_ = writer.Close()
	dir := t.TempDir()
	name := filepath.Join(dir, "untrusted.tar")
	writeFixture(t, name, out.String())
	p, err := Local().loadPreview(context.Background(), name, false, domain.FileSortName)
	if err != nil || len(p.Archive) != 2 || p.Archive[0].Name != "../outside.txt" || p.Archive[1].Kind != "link" {
		t.Fatalf("untrusted member metadata: %+v, err=%v", p, err)
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 1 {
		t.Fatal("archive preview extracted a member")
	}
}

type metadataOnlyReader struct {
	data []byte
	size int64
	read int
}

func (r *metadataOnlyReader) ReadAt(p []byte, offset int64) (int, error) {
	r.read += len(p)
	start := r.size - int64(len(r.data))
	if offset < start {
		return 0, errors.New("attempted to read archive payload")
	}
	return bytes.NewReader(r.data).ReadAt(p, offset-start)
}

func TestZIPReadsOnlyBoundedDirectoryIncludingZIP64(t *testing.T) {
	for _, zip64 := range []bool{false, true} {
		data := bytes.Clone(archiveFixture(t, "zip", 3))
		if zip64 {
			// Upgrade the end metadata to ZIP64 without changing any members.
			end := bytes.Clone(data[len(data)-22:])
			offset := int64(len(data) - 22)
			record := make([]byte, 56)
			copy(record, []byte{'P', 'K', 6, 6})
			binary.LittleEndian.PutUint64(record[4:], 44)
			binary.LittleEndian.PutUint64(record[24:], 3)
			binary.LittleEndian.PutUint64(record[32:], 3)
			binary.LittleEndian.PutUint64(record[40:], uint64(binary.LittleEndian.Uint32(end[12:])))
			locator := make([]byte, 20)
			copy(locator, []byte{'P', 'K', 6, 7})
			binary.LittleEndian.PutUint64(locator[8:], uint64(offset))
			binary.LittleEndian.PutUint32(locator[16:], 1)
			binary.LittleEndian.PutUint16(end[10:], 0xffff)
			data = append(data[:len(data)-22], record...)
			data = append(data, locator...)
			data = append(data, end...)
		}
		reader := &metadataOnlyReader{size: int64(len(data)), data: data}
		entries, truncated, err := zipPreview(context.Background(), reader, reader.size)
		if err != nil || truncated || len(entries) != 3 || reader.read > 256<<10 {
			t.Fatalf("bounded ZIP preview (ZIP64=%v): entries=%d truncated=%v read=%d err=%v", zip64, len(entries), truncated, reader.read, err)
		}
	}
	// A multi-gigabyte archive whose directory is at the end is previewed
	// without downloading its payload. The fake reader refuses all payload I/O.
	data := archiveFixture(t, "zip", 3)
	padding := make([]byte, 65<<10)
	data = append(padding, data...)
	reader := &metadataOnlyReader{size: 8 << 30, data: data}
	entries, _, err := zipPreview(context.Background(), reader, reader.size)
	if err != nil || len(entries) != 3 || reader.read > 256<<10 {
		t.Fatalf("large ZIP metadata-only read: entries=%d read=%d err=%v", len(entries), reader.read, err)
	}
	oversized := bytes.Clone(data)
	binary.LittleEndian.PutUint32(oversized[len(oversized)-22+12:], zipDirectoryLimit+1)
	_, _, err = zipPreview(context.Background(), bytes.NewReader(oversized), int64(len(oversized)))
	if !errors.Is(err, errPreviewReadLimit) {
		t.Fatalf("ZIP directory size limit: %v", err)
	}
}

func TestTARScanBudgetAndCancellation(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "large.tar")
	file, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	writer := tar.NewWriter(file)
	if err := writer.WriteHeader(&tar.Header{Name: "huge.bin", Mode: 0o600, Size: 1 << 30}); err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(1 << 30); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	p, err := Local().loadPreview(context.Background(), name, false, domain.FileSortName)
	if err != nil || p.Kind != PreviewArchive || !p.Truncated || len(p.Archive) != 1 || p.Warning == "" {
		t.Fatal("TAR scan limit was ignored or a partial listing looked complete")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err = zipPreview(ctx, bytes.NewReader(nil), 100)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ZIP ignored cancellation: %v", err)
	}
}

func TestStructuredPreviewsUseFinalSFTPJumpTarget(t *testing.T) {
	fs, raw := remoteFixture(t)
	for _, tc := range []struct {
		name string
		data []byte
		kind PreviewKind
	}{
		{"/config.json", []byte(`{"target":"final","id":9007199254740993}`), PreviewJSON},
		{"/events.ndjson", []byte("{\"target\":\"final\"}\n{\"ok\":true}\n"), PreviewJSONLines},
		{"/report.csv", []byte("name,value\nfinal,42\n"), PreviewTable},
		{"/server.log", []byte("2026-11-17T10:00:00Z ERROR final\n"), PreviewLog},
		{"/files.zip", archiveFixture(t, "zip", 3), PreviewArchive},
		{"/files.tar", archiveFixture(t, "tar", 3), PreviewArchive},
		{"/files.tgz", archiveFixture(t, "tar.gz", 3), PreviewArchive},
		{"/files.tar.zst", archiveFixture(t, "tar.zst", 3), PreviewArchive},
		{"/files.tar.xz", xzFixture(t), PreviewArchive},
		{"/syslog.1.gz", gzipFixture(t, "ERROR final\n"), PreviewLog},
	} {
		if err := raw.Write(tc.name, tc.data); err != nil {
			t.Fatal(err)
		}
		p, err := fs.loadPreview(context.Background(), tc.name, false, domain.FileSortName)
		if err != nil || p.Kind != tc.kind {
			t.Fatalf("jump-target %s preview: %+v err=%v", tc.name, p, err)
		}
		if p.Kind == PreviewArchive && len(p.Archive) != 3 ||
			p.Kind == PreviewTable && p.Table.Rows[1][0] != "final" ||
			p.Kind == PreviewJSON && p.JSON[0].Children[1].Value != "9007199254740993" {
			t.Fatal("jump-target preview changed file contents")
		}
	}
	source := "START\n" + strings.Repeat("INFO old\n", PreviewLimit/4) + "ERROR final-tail\n"
	if err := raw.Write("/large.log", []byte(source)); err != nil {
		t.Fatal(err)
	}
	p, err := fs.loadPreview(context.Background(), "/large.log", false, domain.FileSortName)
	if err != nil || !p.Tail || strings.Contains(p.Text, "START") || !strings.Contains(p.Text, "final-tail") {
		t.Fatal("SFTP log suffix did not use a ranged read")
	}
}

package usage

import (
	"io"
	"os"
	"strings"

	"github.com/klauspost/compress/zstd"
)

func compressedRollout(path string) bool {
	return strings.HasSuffix(strings.ToLower(path), ".jsonl.zst")
}

func isRollout(path string) bool {
	return strings.HasSuffix(strings.ToLower(path), ".jsonl") || compressedRollout(path)
}

type compressedRolloutInput struct {
	*zstd.Decoder
	file *os.File
}

func (input *compressedRolloutInput) Close() error {
	input.Decoder.Close()
	return input.file.Close()
}

func openRolloutInput(path string, offset int64) (io.ReadCloser, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if !compressedRollout(path) {
		if _, err := file.Seek(offset, io.SeekStart); err != nil {
			file.Close()
			return nil, err
		}
		return file, nil
	}
	decoder, err := zstd.NewReader(file, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(128<<20))
	if err != nil {
		file.Close()
		return nil, err
	}
	input := &compressedRolloutInput{Decoder: decoder, file: file}
	if offset > 0 {
		if _, err := io.CopyN(io.Discard, input, offset); err != nil {
			input.Close()
			return nil, err
		}
	}
	return input, nil
}

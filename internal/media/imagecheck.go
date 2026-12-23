package media

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
)

func rejectAnimation(path string, kind mediaKind) error {
	if kind != kindPNG && kind != kindWebP {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	animated, err := imageAnimation(f, kind)
	if err != nil {
		return fmt.Errorf("inspect %s image: %w", kind, err)
	}
	if animated {
		return fmt.Errorf("%w: animated %s", errUnsupported, kind)
	}
	return nil
}

func imageAnimation(f *os.File, kind mediaKind) (bool, error) {
	info, err := f.Stat()
	if err != nil {
		return false, err
	}
	size := info.Size()
	var head [12]byte
	if kind == kindPNG {
		if _, err := io.ReadFull(f, head[:8]); err != nil {
			return false, err
		}
		if string(head[:8]) != "\x89PNG\r\n\x1a\n" {
			return false, fmt.Errorf("bad PNG signature")
		}
	} else {
		if _, err := io.ReadFull(f, head[:]); err != nil {
			return false, err
		}
		if string(head[:4]) != "RIFF" || string(head[8:12]) != "WEBP" {
			return false, fmt.Errorf("bad WebP signature")
		}
		riffEnd := int64(binary.LittleEndian.Uint32(head[4:8])) + 8
		if riffEnd > size || riffEnd < 12 {
			return false, fmt.Errorf("invalid WebP container length")
		}
		size = riffEnd
	}

	for {
		at, err := f.Seek(0, io.SeekCurrent)
		if err != nil {
			return false, err
		}
		if at == size && kind == kindWebP {
			return false, nil
		}
		if size-at < 8 {
			return false, io.ErrUnexpectedEOF
		}
		if _, err := io.ReadFull(f, head[:8]); err != nil {
			return false, err
		}
		var payload, advance int64
		if kind == kindPNG {
			payload = int64(binary.BigEndian.Uint32(head[:4]))
			advance = payload + 4 // CRC
			switch string(head[4:8]) {
			case "acTL":
				return true, nil
			case "IDAT", "IEND":
				return false, nil
			}
		} else {
			payload = int64(binary.LittleEndian.Uint32(head[4:8]))
			advance = payload + payload%2
			switch string(head[:4]) {
			case "ANIM", "ANMF":
				return true, nil
			case "VP8X":
				if payload < 1 || advance > size-at-8 {
					return false, io.ErrUnexpectedEOF
				}
				if _, err := io.ReadFull(f, head[:1]); err != nil {
					return false, err
				}
				if head[0]&0x02 != 0 {
					return true, nil
				}
				advance--
			}
		}
		if advance < 0 || payload > size-at-8 || at+8+payload > size {
			return false, io.ErrUnexpectedEOF
		}
		if end, err := f.Seek(advance, io.SeekCurrent); err != nil || end > size {
			if err != nil {
				return false, err
			}
			return false, io.ErrUnexpectedEOF
		}
	}
}

package main

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"time"
)

// 极简 ZIP 读写（仅用标准库），与 Node 版 utils/zip.js 一致：
//   - 写入：deflate 压缩，体积不变大时回退为 store
//   - 读取：支持 store(0) 与 deflate(8)，限制解压后总大小避免压缩炸弹

type zipEntry struct {
	Name string
	Data []byte
}

func dosDateTime(t time.Time) (uint16, uint16) {
	year := t.Year()
	if year < 1980 {
		year = 1980
	}
	dosTime := uint16((t.Hour() << 11) | (t.Minute() << 5) | (t.Second() >> 1))
	dosDate := uint16(((year - 1980) << 9) | (int(t.Month()) << 5) | t.Day())
	return dosTime, dosDate
}

func createZip(entries []zipEntry) []byte {
	dosTime, dosDate := dosDateTime(time.Now())
	var localChunks bytes.Buffer
	var centralChunks bytes.Buffer
	offset := uint32(0)

	for _, entry := range entries {
		nameBuf := []byte(entry.Name)
		raw := entry.Data
		if raw == nil {
			raw = []byte{}
		}
		crc := crc32.ChecksumIEEE(raw)

		var deflated bytes.Buffer
		fw, _ := flate.NewWriter(&deflated, flate.DefaultCompression)
		_, _ = fw.Write(raw)
		_ = fw.Close()
		useDeflate := deflated.Len() < len(raw)
		data := raw
		method := uint16(0)
		if useDeflate {
			data = deflated.Bytes()
			method = 8
		}

		local := make([]byte, 30)
		binary.LittleEndian.PutUint32(local[0:], 0x04034b50)
		binary.LittleEndian.PutUint16(local[4:], 20)
		binary.LittleEndian.PutUint16(local[6:], 0x0800) // UTF-8 文件名
		binary.LittleEndian.PutUint16(local[8:], method)
		binary.LittleEndian.PutUint16(local[10:], dosTime)
		binary.LittleEndian.PutUint16(local[12:], dosDate)
		binary.LittleEndian.PutUint32(local[14:], crc)
		binary.LittleEndian.PutUint32(local[18:], uint32(len(data)))
		binary.LittleEndian.PutUint32(local[22:], uint32(len(raw)))
		binary.LittleEndian.PutUint16(local[26:], uint16(len(nameBuf)))
		binary.LittleEndian.PutUint16(local[28:], 0)

		localChunks.Write(local)
		localChunks.Write(nameBuf)
		localChunks.Write(data)

		central := make([]byte, 46)
		binary.LittleEndian.PutUint32(central[0:], 0x02014b50)
		binary.LittleEndian.PutUint16(central[4:], 20)
		binary.LittleEndian.PutUint16(central[6:], 20)
		binary.LittleEndian.PutUint16(central[8:], 0x0800)
		binary.LittleEndian.PutUint16(central[10:], method)
		binary.LittleEndian.PutUint16(central[12:], dosTime)
		binary.LittleEndian.PutUint16(central[14:], dosDate)
		binary.LittleEndian.PutUint32(central[16:], crc)
		binary.LittleEndian.PutUint32(central[20:], uint32(len(data)))
		binary.LittleEndian.PutUint32(central[24:], uint32(len(raw)))
		binary.LittleEndian.PutUint16(central[28:], uint16(len(nameBuf)))
		binary.LittleEndian.PutUint32(central[42:], offset)

		centralChunks.Write(central)
		centralChunks.Write(nameBuf)
		offset += uint32(30 + len(nameBuf) + len(data))
	}

	centralBuf := centralChunks.Bytes()
	var out bytes.Buffer
	out.Write(localChunks.Bytes())
	out.Write(centralBuf)

	eocd := make([]byte, 22)
	binary.LittleEndian.PutUint32(eocd[0:], 0x06054b50)
	binary.LittleEndian.PutUint16(eocd[8:], uint16(len(entries)))
	binary.LittleEndian.PutUint16(eocd[10:], uint16(len(entries)))
	binary.LittleEndian.PutUint32(eocd[12:], uint32(len(centralBuf)))
	binary.LittleEndian.PutUint32(eocd[16:], offset)
	out.Write(eocd)
	return out.Bytes()
}

func readZip(buf []byte) ([]zipEntry, error) {
	if len(buf) < 22 {
		return nil, errors.New("不是有效的 ZIP 文件")
	}

	eocd := -1
	minPos := len(buf) - 65557
	if minPos < 0 {
		minPos = 0
	}
	for i := len(buf) - 22; i >= minPos; i-- {
		if i+4 <= len(buf) && binary.LittleEndian.Uint32(buf[i:]) == 0x06054b50 {
			eocd = i
			break
		}
	}
	if eocd < 0 {
		return nil, errors.New("不是有效的 ZIP 文件")
	}

	total := int(binary.LittleEndian.Uint16(buf[eocd+10:]))
	cdSize := int(binary.LittleEndian.Uint32(buf[eocd+12:]))
	cdOffset := int(binary.LittleEndian.Uint32(buf[eocd+16:]))
	if cdOffset < 0 || cdSize < 0 || cdOffset+cdSize > len(buf) {
		return nil, errors.New("ZIP 目录损坏")
	}

	entries := make([]zipEntry, 0)
	pos := cdOffset
	totalOut := 0

	for n := 0; n < total; n++ {
		if pos < 0 || pos+46 > len(buf) || binary.LittleEndian.Uint32(buf[pos:]) != 0x02014b50 {
			return nil, errors.New("ZIP 目录损坏")
		}
		method := int(binary.LittleEndian.Uint16(buf[pos+10:]))
		crc := binary.LittleEndian.Uint32(buf[pos+16:])
		compSize := int(binary.LittleEndian.Uint32(buf[pos+20:]))
		nameLen := int(binary.LittleEndian.Uint16(buf[pos+28:]))
		extraLen := int(binary.LittleEndian.Uint16(buf[pos+30:]))
		commentLen := int(binary.LittleEndian.Uint16(buf[pos+32:]))
		localOffset := int(binary.LittleEndian.Uint32(buf[pos+42:]))
		if pos+46+nameLen > len(buf) {
			return nil, errors.New("ZIP 目录损坏")
		}
		name := string(buf[pos+46 : pos+46+nameLen])
		pos += 46 + nameLen + extraLen + commentLen

		if localOffset < 0 || localOffset+30 > len(buf) || binary.LittleEndian.Uint32(buf[localOffset:]) != 0x04034b50 {
			return nil, errors.New("ZIP 文件头损坏")
		}
		lNameLen := int(binary.LittleEndian.Uint16(buf[localOffset+26:]))
		lExtraLen := int(binary.LittleEndian.Uint16(buf[localOffset+28:]))
		dataStart := localOffset + 30 + lNameLen + lExtraLen
		if compSize < 0 || dataStart < 0 || dataStart+compSize > len(buf) {
			return nil, errors.New("ZIP 数据损坏")
		}

		comp := buf[dataStart : dataStart+compSize]
		var data []byte
		switch method {
		case 0:
			data = append([]byte{}, comp...)
		case 8:
			fr := flate.NewReader(bytes.NewReader(comp))
			limited, err := io.ReadAll(io.LimitReader(fr, 20*1024*1024+1))
			_ = fr.Close()
			if err != nil {
				return nil, err
			}
			data = limited
		default:
			return nil, fmt.Errorf("不支持的 ZIP 压缩方式：%d", method)
		}

		if len(data) > 5*1024*1024 {
			return nil, errors.New("备份内单个文件过大")
		}
		totalOut += len(data)
		if totalOut > 20*1024*1024 {
			return nil, errors.New("备份文件解压后过大")
		}
		if crc32.ChecksumIEEE(data) != crc {
			return nil, errors.New("ZIP 校验失败：" + name)
		}
		entries = append(entries, zipEntry{Name: name, Data: data})
	}
	return entries, nil
}

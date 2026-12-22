package main

import (
	"bytes"
	"encoding/binary"
	"errors"
)

// 公開しているAPKは、だれのPCにもつながっていない。渡すときに、このPCの接続先を署名の区画へ書き足す。
// 署名の区画は、署名で守る範囲の外にあり、知らない番号の項目は無視される決まりなので、署名は有効なまま変わらない。
// https://source.android.com/docs/security/features/apksigning/v2
const (
	originID  = 0x6d61646f // "mado"。android/app/src/main/java/jp/mado/Home.kt と同じ値
	paddingID = 0x42726577 // 区画の大きさを4096の倍数にそろえる詰め物
	sigMagic  = "APK Sig Block 42"
)

var errAPK = errors.New("APKの形が想定と違います")

// stamp は、接続先を書き足したAPKを返す。
func stamp(apk []byte, origin string) ([]byte, error) {
	le := binary.LittleEndian
	end := bytes.LastIndex(apk, []byte("PK\x05\x06")) // ZIPの末尾の記録
	if end < 0 || len(apk) < end+22 {
		return nil, errAPK
	}
	dir := int(le.Uint32(apk[end+16:]))
	if dir < 32 || dir > end || string(apk[dir-16:dir]) != sigMagic {
		return nil, errAPK
	}
	size := le.Uint64(apk[dir-24:])
	if size < 24 || size > uint64(dir-8) {
		return nil, errAPK
	}
	start := dir - int(size) - 8
	var pairs []byte
	for rest := apk[start+8 : dir-24]; len(rest) > 0; {
		if len(rest) < 12 {
			return nil, errAPK
		}
		n := le.Uint64(rest)
		if n < 4 || n > uint64(len(rest)-8) {
			return nil, errAPK
		}
		if id := le.Uint32(rest[8:]); id != originID && id != paddingID {
			pairs = append(pairs, rest[:8+n]...)
		}
		rest = rest[8+n:]
	}
	add := func(id uint32, value []byte) {
		pairs = le.AppendUint64(pairs, uint64(4+len(value)))
		pairs = append(le.AppendUint32(pairs, id), value...)
	}
	add(originID, []byte(origin))
	const frame, head = 8 + 8 + 16, 8 + 4
	add(paddingID, make([]byte, (4096-(frame+len(pairs)+head)%4096)%4096))

	out := make([]byte, 0, len(apk)+4096)
	out = append(out, apk[:start]...)
	total := uint64(len(pairs) + 24)
	out = le.AppendUint64(out, total)
	out = append(out, pairs...)
	out = le.AppendUint64(out, total)
	out = append(out, sigMagic...)
	moved := len(out)
	out = append(out, apk[dir:]...)
	le.PutUint32(out[moved+end-dir+16:], uint32(moved))
	return out, nil
}

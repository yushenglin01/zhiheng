package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"
)

func imageResult() []byte {
	im := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for i := 0; i < 8; i++ {
		im.Set(i, i, color.RGBA{74, 70, 234, 255})
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, im)
	return buf.Bytes()
}
func soundResult() []byte {
	data := make([]byte, 844)
	le := binary.LittleEndian
	copy(data, "RIFF")
	le.PutUint32(data[4:], uint32(len(data)-8))
	copy(data[8:], "WAVEfmt ")
	le.PutUint32(data[16:], 16)
	le.PutUint16(data[20:], 1)
	le.PutUint16(data[22:], 1)
	le.PutUint32(data[24:], 8000)
	le.PutUint32(data[28:], 16000)
	le.PutUint16(data[32:], 2)
	le.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	le.PutUint32(data[40:], uint32(len(data)-44))
	return data
}
func triangle() []byte {
	doc := `{"asset":{"version":"2.0"},"scene":0,"scenes":[{"nodes":[0]}],"nodes":[{"mesh":0}],"meshes":[{"primitives":[{"attributes":{"POSITION":0}}]}],"buffers":[{"byteLength":36}],"bufferViews":[{"buffer":0,"byteLength":36}],"accessors":[{"bufferView":0,"componentType":5126,"type":"VEC3","min":[0,0,0],"max":[1,1,0],"count":3}]}`
	for len(doc)%4 != 0 {
		doc += " "
	}
	data := make([]byte, 28+len(doc)+36)
	le := binary.LittleEndian
	copy(data, "glTF")
	le.PutUint32(data[4:], 2)
	le.PutUint32(data[8:], uint32(len(data)))
	le.PutUint32(data[12:], uint32(len(doc)))
	copy(data[16:], "JSON"+doc)
	dataEnd := data[20+len(doc):]
	le.PutUint32(dataEnd, 36)
	copy(dataEnd[4:], "BIN")
	le.PutUint32(dataEnd[8+12:], 0x3f800000)
	le.PutUint32(dataEnd[8+28:], 0x3f800000)
	return data
}

// Half a second of solid indigo frames, no sound or external resources.
const demoMP4 = "AAAAIGZ0eXBpc29tAAACAGlzb21pc28yYXZjMW1wNDEAAAMvbW9vdgAAAGxtdmhkAAAAAAAAAAAAAAAAAAAD6AAAAfQAAQAAAQAAAAAAAAAAAAAAAAEAAAAAAAAAAAAAAAAAAAABAAAAAAAAAAAAAAAAAABAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAgAAAlp0cmFrAAAAXHRraGQAAAADAAAAAAAAAAAAAAABAAAAAAAAAfQAAAAAAAAAAAAAAAAAAAAAAAEAAAAAAAAAAAAAAAAAAAABAAAAAAAAAAAAAAAAAABAAAAAACAAAAAgAAAAAAAkZWR0cwAAABxlbHN0AAAAAAAAAAEAAAH0AAAAAAABAAAAAAHSbWRpYQAAACBtZGhkAAAAAAAAAAAAAAAAAABAAAAAIABVxAAAAAAALWhkbHIAAAAAAAAAAHZpZGUAAAAAAAAAAAAAAABWaWRlb0hhbmRsZXIAAAABfW1pbmYAAAAUdm1oZAAAAAEAAAAAAAAAAAAAACRkaW5mAAAAHGRyZWYAAAAAAAAAAQAAAAx1cmwgAAAAAQAAAT1zdGJsAAAAvXN0c2QAAAAAAAAAAQAAAK1hdmMxAAAAAAAAAAEAAAAAAAAAAAAAAAAAAAAAACAAIABIAAAASAAAAAAAAAABFExhdmM2My4xLjEwMiBsaWJ4MjY0AAAAAAAAAAAAAAAAGP//AAAAM2F2Y0MBZAAK/+EAGGdkAAqs2UlsBEAAAAMAQAAAAwIDxIllgAEABGjvj8v9+PgAAAAAEHBhc3AAAAABAAAAAQAAABRidHJ0AAAAAAAAAvAAAAAAAAAAGHN0dHMAAAAAAAAAAQAAAAIAABAAAAAAFHN0c3MAAAAAAAAAAQAAAAEAAAAcc3RzYwAAAAAAAAABAAAAAQAAAAIAAAABAAAAHHN0c3oAAAAAAAAAAAAAAAIAAAAiAAAADQAAABRzdGNvAAAAAAAAAAEAAANfAAAAYXVkdGEAAABZbWV0YQAAAAAAAAAhaGRscgAAAAAAAAAAbWRpcmFwcGwAAAAAAAAAAAAAAAAsaWxzdAAAACSpdG9vAAAAHGRhdGEAAAABAAAAAExhdmY2My4xLjEwMgAAAAhmcmVlAAAAN21kYXQAAAAeZYiEABH/4n8F3vpFzjBNf23YOsJcY53vGntlYc59AAAACUGaIRiCH/6rgA=="

func attachMedia(mux *http.ServeMux, secret string) {
	auth := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") == "Bearer "+secret {
			return true
		}
		w.WriteHeader(403)
		return false
	}
	mux.HandleFunc("POST /v1/images/generations", func(w http.ResponseWriter, r *http.Request) {
		var p struct{ Prompt, Model string }
		if !auth(w, r) || json.NewDecoder(r.Body).Decode(&p) != nil || p.Model != "image" || p.Prompt == "" {
			w.WriteHeader(400)
			return
		}
		if p.Prompt == "外链" {
			send(w, map[string]any{"data": []any{map[string]any{"url": "https://unusable.invalid/demo.png"}}})
			return
		}
		if p.Prompt == "中断" {
			w.WriteHeader(503)
			return
		}
		send(w, map[string]any{"data": []any{map[string]any{"b64_json": imageResult()}}})
	})
	for route, field := range map[string]string{"POST /v1/images/edits": "image", "POST /v1/audio/transcriptions": "file"} {
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			if !auth(w, r) {
				return
			}
			f, h, e := r.FormFile(field)
			if e != nil {
				w.WriteHeader(400)
				return
			}
			defer f.Close()
			if h.Size < 12 || r.FormValue("model") == "" {
				w.WriteHeader(400)
				return
			}
			if field == "file" {
				send(w, map[string]any{"text": "内网转写样例"})
				return
			}
			if r.FormValue("prompt") == "" {
				w.WriteHeader(400)
				return
			}
			send(w, map[string]any{"data": []any{map[string]any{"b64_json": imageResult()}}})
		})
	}
	mux.HandleFunc("POST /v1/audio/speech", func(w http.ResponseWriter, r *http.Request) {
		var p struct{ Voice, Input string }
		if !auth(w, r) || json.NewDecoder(r.Body).Decode(&p) != nil || p.Input == "" || p.Voice != "qing" {
			w.WriteHeader(400)
			return
		}
		w.Write(soundResult())
	})
	mux.HandleFunc("POST /render/{kind}/prompt", func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			Graph map[string]struct{ Inputs map[string]string } `json:"prompt"`
		}
		if !auth(w, r) || json.NewDecoder(r.Body).Decode(&p) != nil || p.Graph["1"].Inputs["text"] != "内部简报" || p.Graph["1"].Inputs["readonly"] != "fixed" {
			w.WriteHeader(400)
			return
		}
		send(w, map[string]string{"prompt_id": "run-" + r.PathValue("kind")})
	})
	mux.HandleFunc("GET /render/{kind}/history/{id}", func(w http.ResponseWriter, r *http.Request) {
		kind := r.PathValue("kind")
		if !auth(w, r) || r.PathValue("id") != "run-"+kind {
			w.WriteHeader(400)
			return
		}
		if kind == "slow" {
			send(w, map[string]any{})
			return
		}
		f := map[string]string{"filename": "part-" + kind, "subfolder": "zh/qa", "type": "output"}
		if kind == "invalid" {
			f["subfolder"] = "../other"
		}
		send(w, map[string]any{"run-" + kind: map[string]any{"status": map[string]any{"completed": true, "status_str": "success"}, "outputs": map[string]any{"2": map[string]any{"items": []any{f}}}}})
	})
	mux.HandleFunc("GET /render/{kind}/view", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if !auth(w, r) || q.Get("type") != "output" || q.Get("subfolder") != "zh/qa" || strings.TrimPrefix(q.Get("filename"), "part-") != r.PathValue("kind") {
			w.WriteHeader(400)
			return
		}
		switch r.PathValue("kind") {
		case "music":
			w.Write(soundResult())
		case "video":
			data, _ := base64.StdEncoding.DecodeString(demoMP4)
			w.Write(data)
		case "model3d":
			w.Write(triangle())
		default:
			w.Write(imageResult())
		}
	})
}

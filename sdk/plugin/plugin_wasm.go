//go:build wasip1 && wasm

// Package plugin provides the Netcatty API v1 guest interface for Go WASM
// plugins. Build the guest with GOOS=wasip1 GOARCH=wasm -buildmode=c-shared.
package plugin

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
)

const maxMessageBytes = 1 << 20

type Request struct {
	APIVersion int             `json:"apiVersion"`
	Method     string          `json:"method"`
	Params     json.RawMessage `json:"params,omitempty"`
}

type response struct {
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// Handle decodes one host request and writes one response. Call it from an
// exported netcatty_call function in the guest's main package.
func Handle(handler func(Request) (any, error)) int32 {
	n := inputLength()
	if n > maxMessageBytes {
		return writeResponse(nil, errors.New("request exceeds 1 MiB"))
	}
	data := make([]byte, n)
	i := 0
	for ; i+8 <= len(data); i += 8 {
		binary.LittleEndian.PutUint64(data[i:i+8], inputLoad64(uint64(i)))
	}
	for ; i < len(data); i++ {
		data[i] = byte(inputLoad(uint64(i)))
	}
	var req Request
	if err := json.Unmarshal(data, &req); err != nil {
		return writeResponse(nil, err)
	}
	if req.APIVersion != 1 {
		return writeResponse(nil, errors.New("unsupported Netcatty API version"))
	}
	result, err := handler(req)
	return writeResponse(result, err)
}

// HandleCall adapts a module's method dispatcher to the versioned guest ABI.
func HandleCall(handler func(string, map[string]any) (any, error)) int32 {
	return Handle(func(req Request) (any, error) {
		var params map[string]any
		if len(req.Params) > 0 {
			if err := json.Unmarshal(req.Params, &params); err != nil {
				return nil, err
			}
		}
		return handler(req.Method, params)
	})
}

func writeResponse(result any, err error) int32 {
	reply := response{}
	if err != nil {
		reply.Error = err.Error()
	} else {
		reply.Result, err = json.Marshal(result)
		if err != nil {
			reply.Error = err.Error()
		}
	}
	data, err := json.Marshal(reply)
	if err != nil || len(data) > maxMessageBytes {
		return 1
	}
	ptr := writeBytes(data)
	if ptr == 0 {
		return 1
	}
	outputSet(ptr, uint64(len(data)))
	return 0
}

// CallHost invokes a capability checked by Netcatty, never a native OS API.
func CallHost(method string, params any, result any) error {
	data, err := json.Marshal(map[string]any{"apiVersion": 1, "method": method, "params": params})
	if err != nil {
		return err
	}
	if len(data) > maxMessageBytes {
		return errors.New("host request exceeds 1 MiB")
	}
	ptr := writeBytes(data)
	if ptr == 0 {
		return errors.New("cannot allocate host request")
	}
	out := hostCall(ptr)
	free(ptr)
	if out == 0 {
		return errors.New("empty host response")
	}
	defer free(out)
	n := length(out)
	if n > maxMessageBytes {
		return errors.New("host response exceeds 1 MiB")
	}
	raw := make([]byte, n)
	i := 0
	for ; i+8 <= len(raw); i += 8 {
		binary.LittleEndian.PutUint64(raw[i:i+8], load64(out+uint64(i)))
	}
	for ; i < len(raw); i++ {
		raw[i] = byte(load(out + uint64(i)))
	}
	var reply response
	if err := json.Unmarshal(raw, &reply); err != nil {
		return err
	}
	if reply.Error != "" {
		return errors.New(reply.Error)
	}
	if result != nil {
		if err := json.Unmarshal(reply.Result, result); err != nil {
			return fmt.Errorf("decode host response: %w", err)
		}
	}
	return nil
}

func writeBytes(data []byte) uint64 {
	ptr := alloc(uint64(len(data)))
	if ptr == 0 {
		return 0
	}
	// Extism memory is separate from the guest's WASI memory. Transfer eight
	// bytes per host call to keep bounded documents practical in interpreter mode.
	i := 0
	for ; i+8 <= len(data); i += 8 {
		store64(ptr+uint64(i), binary.LittleEndian.Uint64(data[i:i+8]))
	}
	for ; i < len(data); i++ {
		store(ptr+uint64(i), uint32(data[i]))
	}
	return ptr
}

//go:wasmimport extism:host/env input_length
func inputLength() uint64

//go:wasmimport extism:host/env input_load_u8
func inputLoad(uint64) uint32

//go:wasmimport extism:host/env input_load_u64
func inputLoad64(uint64) uint64

//go:wasmimport extism:host/env alloc
func alloc(uint64) uint64

//go:wasmimport extism:host/env free
func free(uint64)

//go:wasmimport extism:host/env store_u8
func store(uint64, uint32)

//go:wasmimport extism:host/env store_u64
func store64(uint64, uint64)

//go:wasmimport extism:host/env load_u8
func load(uint64) uint32

//go:wasmimport extism:host/env load_u64
func load64(uint64) uint64

//go:wasmimport extism:host/env length
func length(uint64) uint64

//go:wasmimport extism:host/env output_set
func outputSet(uint64, uint64)

//go:wasmimport extism:host/user netcatty_host
func hostCall(uint64) uint64

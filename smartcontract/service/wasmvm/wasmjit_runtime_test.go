/*
 * Copyright (C) 2018 The ontology Authors
 * This file is part of The ontology library.
 *
 * The ontology is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Lesser General Public License
 * as published by the Free Software Foundation, either version 3
 * of the License, or (at your option) any later version.
 *
 * The ontology is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU Lesser General Public License for more details.
 *
 * You should have received a copy of the GNU Lesser General Public License
 * along with the ontology.  If not, see <http://www.gnu.org/licenses/>.
 */

package wasmvm

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"
)

func testWasmModule(exportNames ...string) []byte {
	module := []byte{
		0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,

		// One function type: func().
		0x01, 0x04, 0x01, 0x60, 0x00, 0x00,

		// One function using type zero.
		0x03, 0x02, 0x01, 0x00,
	}

	if len(exportNames) > 0 {
		var exportPayload bytes.Buffer
		exportPayload.WriteByte(byte(len(exportNames)))
		for _, name := range exportNames {
			exportPayload.WriteByte(byte(len(name)))
			exportPayload.WriteString(name)
			exportPayload.Write([]byte{0x00, 0x00})
		}
		module = append(module, 0x07, byte(exportPayload.Len()))
		module = append(module, exportPayload.Bytes()...)
	}

	// One function body with no locals and an end instruction.
	module = append(module, 0x0a, 0x04, 0x01, 0x02, 0x00, 0x0b)
	return module
}

func testWasmModuleWithInvokeType(typeSection []byte) []byte {
	module := []byte{
		0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,

		// One function type supplied by the caller.
		0x01, byte(len(typeSection)),
	}
	module = append(module, typeSection...)

	// One function using type zero.
	module = append(module, 0x03, 0x02, 0x01, 0x00)

	// Export the function as "invoke".
	module = append(module,
		0x07, 0x0a, 0x01, 0x06, 0x69, 0x6e, 0x76, 0x6f, 0x6b, 0x65, 0x00, 0x00,

		// One function body with no locals and an end instruction.
		0x0a, 0x04, 0x01, 0x02, 0x00, 0x0b,
	)
	return module
}

func TestWasmjitValidatePrechecksExports(t *testing.T) {
	tests := []struct {
		name        string
		exportNames []string
		wantErr     string
	}{
		{
			name:        "single non-invoke export",
			exportNames: []string{"foo"},
			wantErr:     "invoke entry function does not export",
		},
		{
			name:    "no export",
			wantErr: "No export in wasm",
		},
		{
			name:        "multiple exports",
			exportNames: []string{"invoke", "foo"},
			wantErr:     "Can only export one entry",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := WasmjitValidate(testWasmModule(test.exportNames...))
			if err == nil {
				t.Fatal("expected validation error")
			}
			if !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestPrecheckWasmAcceptsInvoke(t *testing.T) {
	if err := precheckWasm(testWasmModule("invoke")); err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
}

func TestPrecheckWasmAcceptsImportedInvoke(t *testing.T) {
	const code = "0061736d0100000001090260000060027f7f0002140103656e760c" +
		"6f6e74696f5f72657475726e0001030201000503010001070a0106696e" +
		"766f6b6500010a12011000410042ae113703004100410810000b"
	wasmCode, err := hex.DecodeString(code)
	if err != nil {
		t.Fatal(err)
	}
	if err := precheckWasm(wasmCode); err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
}

func TestPrecheckWasmChecksInvokeSignature(t *testing.T) {
	tests := []struct {
		name        string
		typeSection []byte
		wantErr     string
	}{
		{
			name:        "returns value",
			typeSection: []byte{0x01, 0x60, 0x00, 0x01, 0x7f},
			wantErr:     "Invoke function return sig error",
		},
		{
			name:        "accepts parameter",
			typeSection: []byte{0x01, 0x60, 0x01, 0x7f, 0x00},
			wantErr:     "Invoke function param sig error",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := precheckWasm(testWasmModuleWithInvokeType(test.typeSection))
			if err == nil {
				t.Fatal("expected validation error")
			}
			if !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestPrecheckWasmRejectsOutOfRangeInvoke(t *testing.T) {
	module := []byte{
		0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,
		0x01, 0x04, 0x01, 0x60, 0x00, 0x00,
		0x03, 0x02, 0x01, 0x00,
		// "invoke" points to function index one, but only index zero exists.
		0x07, 0x0a, 0x01, 0x06, 0x69, 0x6e, 0x76, 0x6f, 0x6b, 0x65, 0x00, 0x01,
		0x0a, 0x04, 0x01, 0x02, 0x00, 0x0b,
	}
	err := precheckWasm(module)
	if err == nil {
		t.Fatal("expected validation error")
	}
	if !strings.Contains(err.Error(), "invoke entry function index is out of range") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestPrecheckWasmRejectsStartSection(t *testing.T) {
	module := []byte{
		0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,
		0x01, 0x04, 0x01, 0x60, 0x00, 0x00,
		0x03, 0x02, 0x01, 0x00,
		0x07, 0x0a, 0x01, 0x06, 0x69, 0x6e, 0x76, 0x6f, 0x6b, 0x65, 0x00, 0x00,
		// Start function index zero.
		0x08, 0x01, 0x00,
		0x0a, 0x04, 0x01, 0x02, 0x00, 0x0b,
	}
	err := precheckWasm(module)
	if err == nil {
		t.Fatal("expected validation error")
	}
	if !strings.Contains(err.Error(), "start entry is not supported") {
		t.Fatalf("unexpected error: %v", err)
	}
}

/*
 * Copyright (C) 2018 The ontology Authors
 * This file is part of The ontology library.
 *
 * The ontology is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Lesser General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * The ontology is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU Lesser General Public License for more details.
 *
 * You should have received a copy of the GNU Lesser General Public License
 * along with The ontology.  If not, see <http://www.gnu.org/licenses/>.
 */

package localrpc

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLocalOnlyHandler(t *testing.T) {
	handler := localOnlyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.WriteHeader(http.StatusOK)
	}))

	request := func(host, origin, contentType, method string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://"+host+"/", strings.NewReader(`{}`))
		req.Host = host
		req.Header.Set("Content-Type", contentType)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		return recorder
	}

	recorder := request("127.0.0.1:20336", "", "application/json", http.MethodPost)
	if recorder.Code != http.StatusOK {
		t.Fatalf("valid local request rejected: %d", recorder.Code)
	}
	if recorder.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("local RPC response exposed CORS headers")
	}
	if got := request("evil.example:20336", "", "application/json", http.MethodPost).Code; got != http.StatusForbidden {
		t.Fatalf("non-loopback host accepted: %d", got)
	}
	if got := request("127.0.0.1:20336", "https://evil.example", "application/json", http.MethodPost).Code; got != http.StatusForbidden {
		t.Fatalf("cross-origin request accepted: %d", got)
	}
	if got := request("127.0.0.1:20336", "", "text/plain", http.MethodPost).Code; got != http.StatusUnsupportedMediaType {
		t.Fatalf("non-JSON request accepted: %d", got)
	}
}

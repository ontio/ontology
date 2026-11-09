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

// Package localrpc privides a function to start local rpc server
package localrpc

import (
	"fmt"
	"mime"
	"net"
	"net/http"
	"strconv"

	cfg "github.com/ontio/ontology/common/config"
	"github.com/ontio/ontology/common/log"
	"github.com/ontio/ontology/http/httpserver"
	"github.com/ontio/ontology/http/jsonrpc"
)

const (
	LOCAL_HOST string = "127.0.0.1"
)

var LocalRpcMux = jsonrpc.NewRPCHandler()

func StartLocalServer() error {
	log.Debug()
	rpcMux := LocalRpcMux

	rpcMux.HandleFunc("getneighbor", GetNeighbor)
	rpcMux.HandleFunc("getnodestate", GetNodeState)
	rpcMux.HandleFunc("setdebuginfo", SetDebugInfo)

	mux := http.NewServeMux()
	mux.Handle("/", localOnlyHandler(rpcMux))
	server := httpserver.New(mux)
	server.Addr = LOCAL_HOST + ":" + strconv.Itoa(int(cfg.DefConfig.Rpc.HttpLocalPort))
	if err := server.ListenAndServe(); err != nil {
		return fmt.Errorf("ListenAndServe error:%s", err)
	}
	return nil
}

func localOnlyHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || contentType != "application/json" {
			http.Error(w, "content type must be application/json", http.StatusUnsupportedMediaType)
			return
		}
		if r.Header.Get("Origin") != "" {
			http.Error(w, "cross-origin requests are not allowed", http.StatusForbidden)
			return
		}
		host := r.Host
		if parsedHost, _, err := net.SplitHostPort(r.Host); err == nil {
			host = parsedHost
		}
		if host != "localhost" {
			ip := net.ParseIP(host)
			if ip == nil || !ip.IsLoopback() {
				http.Error(w, "request host must be loopback", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(noCORSResponseWriter{ResponseWriter: w}, r)
	})
}

type noCORSResponseWriter struct {
	http.ResponseWriter
}

func (w noCORSResponseWriter) WriteHeader(statusCode int) {
	w.Header().Del("Access-Control-Allow-Origin")
	w.Header().Del("Access-Control-Allow-Headers")
	w.ResponseWriter.WriteHeader(statusCode)
}

func (w noCORSResponseWriter) Write(data []byte) (int, error) {
	w.Header().Del("Access-Control-Allow-Origin")
	w.Header().Del("Access-Control-Allow-Headers")
	return w.ResponseWriter.Write(data)
}

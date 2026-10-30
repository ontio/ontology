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

package graphql

import (
	"fmt"
	"net"
	"net/http"
	"strconv"

	"github.com/graph-gophers/graphql-go"
	"github.com/graph-gophers/graphql-go/relay"
	"github.com/ontio/ontology/common"
	"github.com/ontio/ontology/common/config"
	"github.com/ontio/ontology/common/log"
	"github.com/ontio/ontology/core/payload"
	"github.com/ontio/ontology/core/types"
	"github.com/ontio/ontology/http/base/actor"
	comm "github.com/ontio/ontology/http/base/common"
	"github.com/ontio/ontology/http/graphql/schema"
	"github.com/ontio/ontology/http/httpserver"
	"github.com/ontio/ontology/smartcontract/service/native/utils"
	"golang.org/x/net/netutil"
)

var ontSchema *graphql.Schema

func init() {
	resolver := &resolver{}
	s, err := schema.Asset("schema.graphql")
	if err != nil {
		panic(err)
	}

	ontSchema = graphql.MustParseSchema(string(s), resolver, graphql.UseFieldResolvers())
}

type resolver struct{}
type block struct {
	Header       *header
	Transactions []*transaction
}

type header struct {
	Version        Uint32
	Hash           H256
	PrevHash       H256
	Height         Uint32
	Timestamp      Uint32
	BlockRoot      H256
	TxsRoot        H256
	ConsensusData  Uint64
	NextBookkeeper Addr
	Bookkeepers    []PubKey
	SigData        []string
}

type invokeCodePayload struct {
	Code string
}

type deployCodePayload struct {
	Code    string
	VmType  string
	Name    string
	Version string
	Author  string
	Email   string
	Desc    string
}

type eip155Payload struct {
	Code string
}

type TxPayload struct {
	pl interface{}
}

func (self *TxPayload) ToInvokeCode() (*invokeCodePayload, bool) {
	pl, ok := self.pl.(*invokeCodePayload)
	return pl, ok
}

func (self *TxPayload) ToDeployCode() (*deployCodePayload, bool) {
	pl, ok := self.pl.(*deployCodePayload)
	return pl, ok
}

func (self *TxPayload) Code() string {
	switch pd := self.pl.(type) {
	case *invokeCodePayload:
		return pd.Code
	case *deployCodePayload:
		return pd.Code
	case *eip155Payload:
		return pd.Code
	default:
		return ""
	}
}

func NewTxPayload(pl types.Payload) (*TxPayload, error) {
	switch val := pl.(type) {
	case *payload.InvokeCode:
		return &TxPayload{pl: &invokeCodePayload{Code: common.ToHexString(val.Code)}}, nil
	case *payload.DeployCode:
		vmty := "Neo"
		if val.VmType() == payload.WASMVM_TYPE {
			vmty = "Wasm"
		}
		dp := &deployCodePayload{
			Code:    common.ToHexString(val.GetRawCode()),
			VmType:  vmty,
			Name:    val.Name,
			Version: val.Version,
			Author:  val.Author,
			Email:   val.Email,
			Desc:    val.Description,
		}
		return &TxPayload{pl: dp}, nil
	case *payload.EIP155Code:
		return &TxPayload{pl: &eip155Payload{Code: common.ToHexString(common.SerializeToBytes(val))}}, nil
	default:
		panic("unreachable")
	}
}

func NewTransaction(tx *types.Transaction, height uint32) (*transaction, error) {
	if tx == nil {
		return nil, fmt.Errorf("transaction is nil")
	}
	ty := convTxType(tx)
	txPayload, err := NewTxPayload(tx.Payload)
	if err != nil {
		return nil, err
	}
	var sigs []*Sig
	for _, sig := range tx.Sigs {
		var sigdata []string
		for _, data := range sig.SigData {
			sigdata = append(sigdata, common.ToHexString(data))
		}
		var pubkey []PubKey
		for _, val := range sig.PubKeys {
			pubkey = append(pubkey, PubKey(common.PubKeyToHex(val)))
		}
		sigs = append(sigs, &Sig{
			SigData: sigdata,
			PubKeys: pubkey,
			M:       Uint32(sig.M),
		})
	}
	t := &transaction{
		Version:  Uint32(tx.Version),
		Hash:     H256(tx.Hash()),
		Nonce:    Uint32(tx.Nonce),
		TxType:   ty,
		GasPrice: Uint32(tx.GasPrice),
		GasLimit: Uint32(tx.GasLimit),
		Payer:    Addr{tx.Payer},
		Payload:  txPayload,
		Sigs:     sigs,
		Height:   Uint32(height),
	}

	return t, nil
}

func NewBlock(b *types.Block) (*block, error) {
	if b == nil || b.Header == nil {
		return nil, fmt.Errorf("block not found")
	}
	var txs []*transaction
	for _, tx := range b.Transactions {
		converted, err := NewTransaction(tx, b.Header.Height)
		if err != nil {
			return nil, err
		}
		txs = append(txs, converted)
	}
	return &block{
		Header:       NewHeader(b.Header),
		Transactions: txs,
	}, nil
}

func NewHeader(h *types.Header) *header {
	var pubKeys []PubKey
	for _, k := range h.Bookkeepers {
		pubKeys = append(pubKeys, PubKey(common.PubKeyToHex(k)))
	}
	var sigData []string
	for _, sig := range h.SigData {
		sigData = append(sigData, common.ToHexString(sig))
	}

	hd := &header{
		Version:        Uint32(h.Version),
		Hash:           H256(h.Hash()),
		PrevHash:       H256(h.PrevBlockHash),
		Height:         Uint32(h.Height),
		Timestamp:      Uint32(h.Timestamp),
		BlockRoot:      H256(h.BlockRoot),
		TxsRoot:        H256(h.TransactionsRoot),
		ConsensusData:  Uint64(h.ConsensusData),
		NextBookkeeper: Addr{h.NextBookkeeper},
		Bookkeepers:    pubKeys,
		SigData:        sigData,
	}

	return hd
}

func (self *resolver) GetBlockByHeight(args struct{ Height Uint32 }) (*block, error) {
	b, err := actor.GetBlockByHeight(uint32(args.Height))
	if err != nil {
		return nil, err
	}

	return NewBlock(b)
}

func (self *resolver) GetBlockByHash(args struct{ Hash H256 }) (*block, error) {
	b, err := actor.GetBlockFromStore(common.Uint256(args.Hash))
	if err != nil {
		return nil, err
	}

	return NewBlock(b)
}

func (self *resolver) GetBlockHash(args struct{ Height Uint32 }) H256 {
	return H256(actor.GetBlockHashFromStore(uint32(args.Height)))
}

type balance struct {
	Ont    Uint64
	Ong    Uint64
	Height Uint32
}

type TxType string

const INVOKE_NEO TxType = "INVOKE_NEO"
const INVOKE_WASM TxType = "INVOKE_WASM"
const DEPLOY_NEO TxType = "DEPLOY_NEO"
const DEPLOY_WASM TxType = "DEPLOY_WASM"
const EIP155 TxType = "EIP155"

func convTxType(tx *types.Transaction) TxType {
	switch pl := tx.Payload.(type) {
	case *payload.InvokeCode:
		switch tx.TxType {
		case types.InvokeNeo:
			return INVOKE_NEO
		case types.InvokeWasm:
			return INVOKE_WASM
		default:
			panic("unreachable")
		}
	case *payload.EIP155Code:
		return EIP155
	case *payload.DeployCode:
		switch pl.VmType() {
		case payload.NEOVM_TYPE:
			return DEPLOY_NEO
		case payload.WASMVM_TYPE:
			return DEPLOY_WASM
		default:
			panic("unreachable")
		}
	default:
		panic("unreachable")
	}
}

type transaction struct {
	Version  Uint32
	Hash     H256
	Nonce    Uint32
	TxType   TxType
	GasPrice Uint32
	GasLimit Uint32
	Payer    Addr
	Payload  *TxPayload
	Sigs     []*Sig
	Height   Uint32
}

type Sig struct {
	SigData []string
	PubKeys []PubKey
	M       Uint32
}

func (self *resolver) GetTx(args struct{ Hash H256 }) (*transaction, error) {
	height, tx, err := actor.GetTxnWithHeightByTxHash(common.Uint256(args.Hash))
	if err != nil {
		return nil, err
	}

	if tx == nil {
		return nil, fmt.Errorf("transaction not found")
	}
	return NewTransaction(tx, height)
}

func (self *resolver) GetBalance(args struct{ Addr Addr }) (*balance, error) {
	balances, height, err := comm.GetNativeTokenBalance(0,
		[]common.Address{utils.OntContractAddress, utils.OngContractAddress}, args.Addr.Address, true)
	if err != nil {
		return nil, err
	}

	return &balance{
		Height: Uint32(height),
		Ont:    Uint64(balances[0].MustToInteger64()),
		Ong:    Uint64(balances[1].MustToInteger64()),
	}, nil
}

func StartServer(cfg *config.GraphQLConfig) {
	if !cfg.EnableGraphQL || cfg.GraphQLPort == 0 {
		return
	}

	serverMut := http.NewServeMux()
	serverMut.HandleFunc("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(page)
	}))

	queryHandler := &relay.Handler{Schema: ontSchema}
	serverMut.Handle("/query", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		queryHandler.ServeHTTP(w, r)
	}))

	server := httpserver.New(serverMut)
	listener, err := net.Listen("tcp", ":"+strconv.Itoa(int(cfg.GraphQLPort)))
	if err != nil {
		log.Error("start graphql server error: %s", err)
		return
	}
	if cfg.MaxConnections > 0 {
		listener = netutil.LimitListener(listener, int(cfg.MaxConnections))
	}

	log.Infof("start GraphQL service on %d", cfg.GraphQLPort)
	log.Error(server.Serve(listener))
}

var page = []byte(`
<!DOCTYPE html>
<html>
	<head>
		<link href="https://cdnjs.cloudflare.com/ajax/libs/graphiql/0.11.11/graphiql.min.css" rel="stylesheet" />
		<script src="https://cdnjs.cloudflare.com/ajax/libs/es6-promise/4.1.1/es6-promise.auto.min.js"></script>
		<script src="https://cdnjs.cloudflare.com/ajax/libs/fetch/2.0.3/fetch.min.js"></script>
		<script src="https://cdnjs.cloudflare.com/ajax/libs/react/16.2.0/umd/react.production.min.js"></script>
		<script src="https://cdnjs.cloudflare.com/ajax/libs/react-dom/16.2.0/umd/react-dom.production.min.js"></script>
		<script src="https://cdnjs.cloudflare.com/ajax/libs/graphiql/0.11.11/graphiql.min.js"></script>
	</head>
	<body style="width: 100%; height: 100%; margin: 0; overflow: hidden;">
		<div id="graphiql" style="height: 100vh;">Loading...</div>
		<script>
			function graphQLFetcher(graphQLParams) {
				return fetch("/query", {
					method: "post",
					body: JSON.stringify(graphQLParams),
					credentials: "include",
				}).then(function (response) {
					return response.text();
				}).then(function (responseBody) {
					try {
						return JSON.parse(responseBody);
					} catch (error) {
						return responseBody;
					}
				});
			}

			ReactDOM.render(
				React.createElement(GraphiQL, {fetcher: graphQLFetcher}),
				document.getElementById("graphiql")
			);
		</script>
	</body>
</html>
`)

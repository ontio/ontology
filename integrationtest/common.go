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
package integrationtest

import (
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"math/big"
	"os"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	types2 "github.com/ethereum/go-ethereum/core/types"
	"github.com/ontio/ontology-crypto/keypair"
	"github.com/ontio/ontology/account"
	"github.com/ontio/ontology/common"
	"github.com/ontio/ontology/common/config"
	"github.com/ontio/ontology/common/constants"
	"github.com/ontio/ontology/common/log"
	vconfig "github.com/ontio/ontology/consensus/vbft/config"
	"github.com/ontio/ontology/core/genesis"
	"github.com/ontio/ontology/core/ledger"
	"github.com/ontio/ontology/core/payload"
	"github.com/ontio/ontology/core/signature"
	"github.com/ontio/ontology/core/types"
	cutils "github.com/ontio/ontology/core/utils"
	"github.com/ontio/ontology/smartcontract/service/native"
	"github.com/ontio/ontology/smartcontract/service/native/ont"
	nutils "github.com/ontio/ontology/smartcontract/service/native/utils"
)

var testBookkeepers []*account.Account

func newIntegrationGenesisConfig(bookkeepers []keypair.PublicKey) *config.GenesisConfig {
	genesisConfig := *config.MainNetConfig
	vbftConfig := *config.MainNetConfig.VBFT
	vbftConfig.Peers = make([]*config.VBFTPeerStakeInfo, 0, len(bookkeepers))
	for index, publicKey := range bookkeepers {
		address := types.AddressFromPubKey(publicKey)
		vbftConfig.Peers = append(vbftConfig.Peers, &config.VBFTPeerStakeInfo{
			Index:      uint32(index + 1),
			PeerPubkey: hex.EncodeToString(keypair.SerializePublicKey(publicKey)),
			Address:    address.ToBase58(),
		})
	}
	genesisConfig.VBFT = &vbftConfig
	return &genesisConfig
}

func NewLedger() (*ledger.Ledger, *account.Account) {
	datadir := "testdata"
	err := os.RemoveAll(datadir)
	defer func() {
		_ = os.RemoveAll(datadir)
		_ = os.RemoveAll(log.PATH)
	}()
	checkErr(err)
	log.Trace("Node version: ", config.Version)

	acct := account.NewAccount("")
	testBookkeepers = make([]*account.Account, 7)
	bookkeepers := make([]keypair.PublicKey, 0, len(testBookkeepers))
	for index := range testBookkeepers {
		testBookkeepers[index] = account.NewAccount("")
		bookkeepers = append(bookkeepers, testBookkeepers[index].PublicKey)
	}
	bookkeepers = keypair.SortPublicKeys(bookkeepers)
	config.DefConfig.Genesis = newIntegrationGenesisConfig(bookkeepers)
	config.DefConfig.P2PNode.NetworkId = 3

	//Init event hub
	//events.Init()

	registerOng := native.Contracts[nutils.OngContractAddress]
	native.Contracts[nutils.OngContractAddress] = func(service *native.NativeService) {
		registerOng(service)
		service.Register(ont.INIT_NAME, func(service *native.NativeService) ([]byte, error) {
			contract := service.ContextRef.CurrentContext().ContractAddress
			amount := nutils.GenUInt64StorageItem(constants.ONG_TOTAL_SUPPLY)
			service.CacheDB.Put(ont.GenTotalSupplyKey(contract), amount.ToArray())
			service.CacheDB.Put(ont.GenBalanceKey(contract, acct.Address), amount.ToArray())
			return nutils.BYTE_TRUE, nil
		})
	}
	defer func() {
		native.Contracts[nutils.OngContractAddress] = registerOng
	}()

	log.Info("1. Loading the Ledger")
	genblock, err := genesis.BuildGenesisBlock(bookkeepers, config.DefConfig.Genesis)
	checkErr(err)
	database, err := ledger.InitLedger(datadir, 1000000, bookkeepers, genblock)
	checkErr(err)
	ledger.DefLedger = database
	return database, acct
}

func makeBlock(_ *account.Account, txs []*types.Transaction) (*types.Block, error) {
	bookkeepers := make([]keypair.PublicKey, 0, len(testBookkeepers))
	for _, bookkeeper := range testBookkeepers {
		bookkeepers = append(bookkeepers, bookkeeper.PublicKey)
	}
	nextBookkeeper, err := types.AddressFromBookkeepers(bookkeepers)
	if err != nil {
		return nil, fmt.Errorf("GetBookkeeperAddress error:%s", err)
	}
	prevHash := ledger.DefLedger.GetCurrentBlockHash()
	height := ledger.DefLedger.GetCurrentBlockHeight()

	nonce := uint64(height)
	var txHash []common.Uint256
	for _, t := range txs {
		txHash = append(txHash, t.Hash())
	}

	txRoot := common.ComputeMerkleRoot(txHash)

	blockRoot := ledger.DefLedger.GetBlockRootWithNewTxRoots(height+1, []common.Uint256{txRoot})
	consensusPayload, err := json.Marshal(&vconfig.VbftBlockInfo{
		Proposer:           1,
		LastConfigBlockNum: 0,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal consensus payload error:%s", err)
	}
	header := &types.Header{
		Version:          0,
		PrevBlockHash:    prevHash,
		TransactionsRoot: txRoot,
		BlockRoot:        blockRoot,
		Timestamp:        constants.GENESIS_BLOCK_TIMESTAMP + height + 1,
		Height:           height + 1,
		ConsensusData:    nonce,
		ConsensusPayload: consensusPayload,
		NextBookkeeper:   nextBookkeeper,
	}
	block := &types.Block{
		Header:       header,
		Transactions: txs,
	}

	blockHash := block.Hash()

	block.Header.Bookkeepers = bookkeepers
	sigByPubKey := make(map[string][]byte, len(testBookkeepers))
	for _, bookkeeper := range testBookkeepers {
		sig, err := signature.Sign(bookkeeper, blockHash[:])
		if err != nil {
			return nil, fmt.Errorf("signature, Sign error:%s", err)
		}
		pubKey := keypair.SerializePublicKey(bookkeeper.PublicKey)
		sigByPubKey[string(pubKey)] = sig
	}
	block.Header.SigData = make([][]byte, 0, len(bookkeepers))
	for _, publicKey := range bookkeepers {
		pubKey := keypair.SerializePublicKey(publicKey)
		sig, ok := sigByPubKey[string(pubKey)]
		if !ok {
			return nil, fmt.Errorf("missing signature for bookkeeper %s", hex.EncodeToString(pubKey))
		}
		block.Header.SigData = append(block.Header.SigData, sig)
	}
	return block, nil
}

func newNativeTx(contractAddress common.Address, version byte, gasPrice, gasLimit uint64, method string, params []interface{}) *types.MutableTransaction {
	invokeCode, err := cutils.BuildNativeInvokeCode(contractAddress, version, method, params)
	checkErr(err)
	invokePayload := &payload.InvokeCode{
		Code: invokeCode,
	}
	tx := &types.MutableTransaction{
		GasPrice: gasPrice,
		GasLimit: gasLimit,
		TxType:   types.InvokeNeo,
		Nonce:    uint32(time.Now().Unix()),
		Payload:  invokePayload,
		Sigs:     nil,
	}
	return tx
}

func loadContract(filePath string) []byte {
	if common.FileExisted(filePath) {
		raw, err := ioutil.ReadFile(filePath)
		checkErr(err)
		code, err := hex.DecodeString(strings.TrimSpace(string(raw)))
		if err != nil {
			return raw
		} else {
			return code
		}
	} else {
		panic("no existed file:" + filePath)
	}
}

func NewDeployEvmContract(privateKey *ecdsa.PrivateKey, nonce int64, gasPrice, gasLimit uint64, msgValue int64, code []byte, jsonABI string, params ...interface{}) *types2.Transaction {
	chainId := big.NewInt(int64(config.DefConfig.P2PNode.EVMChainId))
	opts, err := bind.NewKeyedTransactorWithChainID(privateKey, chainId)
	checkErr(err)
	opts.GasPrice = big.NewInt(int64(gasPrice * constants.GWei))
	opts.Nonce = big.NewInt(nonce)
	opts.GasLimit = gasLimit
	parsed, err := abi.JSON(strings.NewReader(jsonABI))
	checkErr(err)
	input, err := parsed.Pack("", params...)
	checkErr(err)
	input = append(code, input...)
	deployTx := types2.NewContractCreation(opts.Nonce.Uint64(), big.NewInt(msgValue), opts.GasLimit, opts.GasPrice, input)
	signedTx, err := opts.Signer(opts.From, deployTx)
	checkErr(err)
	return signedTx
}

func checkErr(err error) {
	if err != nil {
		panic(err)
	}
}

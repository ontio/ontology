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

package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"math/big"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	types2 "github.com/ethereum/go-ethereum/core/types"
	"github.com/ontio/ontology-crypto/keypair"
	"github.com/ontio/ontology/account"
	"github.com/ontio/ontology/cmd/utils"
	"github.com/ontio/ontology/common"
	"github.com/ontio/ontology/common/config"
	"github.com/ontio/ontology/common/constants"
	"github.com/ontio/ontology/common/log"
	vconfig "github.com/ontio/ontology/consensus/vbft/config"
	"github.com/ontio/ontology/core/genesis"
	"github.com/ontio/ontology/core/ledger"
	"github.com/ontio/ontology/core/payload"
	"github.com/ontio/ontology/core/signature"
	"github.com/ontio/ontology/core/store"
	"github.com/ontio/ontology/core/store/ledgerstore"
	"github.com/ontio/ontology/core/types"
	utils2 "github.com/ontio/ontology/core/utils"
	"github.com/ontio/ontology/events"
	common2 "github.com/ontio/ontology/http/base/common"
	"github.com/ontio/ontology/smartcontract/service/native"
	"github.com/ontio/ontology/smartcontract/service/native/ont"
	nutils "github.com/ontio/ontology/smartcontract/service/native/utils"
	"github.com/ontio/ontology/smartcontract/service/wasmvm"
	vmtypes "github.com/ontio/ontology/vm/neovm/types"
	common3 "github.com/ontio/ontology/wasmtest/common"
	"github.com/ontio/wagon/exec"
	"github.com/ontio/wagon/wasm"
)

const contractDir2 = "test-contract"
const contractDir = "testwasmdata"
const testcaseMethod = "testcase"

var testBookkeepers []*account.Account

func NewDeployWasmContract(signer *account.Account, code []byte) (*types.Transaction, error) {
	mutable, err := utils.NewDeployCodeTransaction(0, 100000000, code, payload.WASMVM_TYPE, "name", "version",
		"author", "email", "desc")
	if err != nil {
		return nil, err
	}
	err = utils.SignTransaction(signer, mutable)
	if err != nil {
		return nil, err
	}
	tx, err := mutable.IntoImmutable()
	return tx, err
}

func NewDeployNeoContract(signer *account.Account, code []byte) (*types.Transaction, error) {
	mutable, err := utils.NewDeployCodeTransaction(0, 100000000, code, payload.NEOVM_TYPE, "name", "version",
		"author", "email", "desc")
	if err != nil {
		return nil, err
	}
	err = utils.SignTransaction(signer, mutable)
	if err != nil {
		return nil, err
	}
	tx, err := mutable.IntoImmutable()
	return tx, err
}

func NewDeployEvmContract(opts *bind.TransactOpts, code []byte, jsonABI string, params ...interface{}) (*types2.Transaction, error) {
	parsed, err := abi.JSON(strings.NewReader(jsonABI))
	checkErr(err)
	input, err := parsed.Pack("", params...)
	checkErr(err)
	input = append(code, input...)
	deployTx := types2.NewContractCreation(opts.Nonce.Uint64(), opts.Value, opts.GasLimit, opts.GasPrice, input)
	signedTx, err := opts.Signer(opts.From, deployTx)
	checkErr(err)
	return signedTx, err
}

func GenNeoTextCaseTransaction(contract common.Address, database *ledger.Ledger) [][]common3.TestCase {
	params := make([]interface{}, 0)
	method := string("testcase")
	// neovm entry api is def Main(method, args). and testcase method api need no other args, so pass a random args to entry api.
	operation := 1
	params = append(params, method)
	params = append(params, operation)
	tx, err := common2.NewNeovmInvokeTransaction(0, 100000000, contract, params)
	imt, err := tx.IntoImmutable()
	if err != nil {
		panic(err)
	}
	res, err := database.PreExecuteContract(imt)
	if err != nil {
		panic(err)
	}

	ret := res.Result.(string)
	jsonCase, err := common.HexToBytes(ret)

	if err != nil {
		panic(err)
	}
	if len(jsonCase) == 0 {
		panic("failed to get testcase data from contract")
	}
	var testCase [][]common3.TestCase
	err = json.Unmarshal([]byte(jsonCase), &testCase)
	if err != nil {
		panic("failed Unmarshal")
	}
	return testCase
}

func ExactTestCase(code []byte) [][]common3.TestCase {
	networkID := config.DefConfig.P2PNode.NetworkId
	config.DefConfig.P2PNode.NetworkId = config.NETWORK_ID_MAIN_NET
	defer func() {
		config.DefConfig.P2PNode.NetworkId = networkID
	}()

	m, err := wasm.ReadModule(bytes.NewReader(code), func(name string) (*wasm.Module, error) {
		switch name {
		case "env":
			return wasmvm.NewHostModule(), nil
		}
		return nil, fmt.Errorf("module %q unknown", name)
	})
	checkErr(err)

	compiled, err := exec.CompileModule(m)
	checkErr(err)

	vm, err := exec.NewVMWithCompiled(compiled, 10*1024*1024)
	checkErr(err)

	param := common.NewZeroCopySink(nil)
	param.WriteString(testcaseMethod)
	envGasLimit := uint64(100000000000000)
	envExecStep := uint64(100000000000000)
	// Testcase extraction runs before the audit fork and only needs the host
	// methods used by the testcase entry point, not a ledger-backed service.
	host := &wasmvm.Runtime{
		Input: param.Bytes(),
		Service: &wasmvm.WasmVmService{
			ExecStep: &envExecStep,
		},
	}
	vm.HostData = host
	vm.RecoverPanic = true
	vm.ExecMetrics = &exec.Gas{GasLimit: &envGasLimit, GasPrice: 0, GasFactor: 5, ExecStep: &envExecStep}
	vm.CallStackDepth = 1024

	entry := compiled.RawModule.Export.Entries["invoke"]
	index := int64(entry.Index)
	_, err = vm.ExecCode(index)
	checkErr(err)

	var testCase [][]common3.TestCase
	source := common.NewZeroCopySource(host.Output)
	jsonCase, _, _, _ := source.NextString()

	if len(jsonCase) == 0 {
		panic("failed to get testcase data from contract")
	}

	err = json.Unmarshal([]byte(jsonCase), &testCase)
	checkErr(err)

	return testCase
}

type Item struct {
	File     string
	Contract []byte
}

func LoadContracts(dir string) ([]Item, error) {
	contracts := make([]Item, 0)
	fnames, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		return nil, err
	}

	sort.Strings(fnames)

	for _, name := range fnames {
		if !(strings.HasSuffix(name, ".wasm") || strings.HasSuffix(name, ".avm") ||
			strings.HasSuffix(name, ".evm")) {
			continue
		}
		code := loadContract(name)
		con := Item{
			File:     path.Base(name),
			Contract: code,
		}
		contracts = append(contracts, con)
	}

	return contracts, nil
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

func init() {
	log.InitLog(log.InfoLog, log.PATH, log.Stdout)
	runtime.GOMAXPROCS(4)
}

func checkErr(err error) {
	if err != nil {
		panic(err)
	}
}

func newWasmTestGenesisConfig(bookkeepers []keypair.PublicKey) *config.GenesisConfig {
	genesisConfig := *config.MainNetConfig
	vbftConfig := *config.MainNetConfig.VBFT

	// The test ledger uses its own bookkeepers. The genesis consensus config
	// must match them, otherwise header verification loads the mainnet's seven
	// peers and requires five signatures.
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

func assertPreExecResultEqual(jit, interpreter *store.PreExecResult) {
	// Block execution charges gas through the interpreter. JIT is exercised for
	// result compatibility here, while gas accounting is covered by VM tests.
	assertEq(jit.State, interpreter.State)
	assertEq(jit.Result, interpreter.Result)
	assertEq(jit.Notify, interpreter.Notify)
}

func overrideNativeTokenInit(contractAddress common.Address, totalSupply uint64, holder common.Address) func() {
	original := native.Contracts[contractAddress]
	native.Contracts[contractAddress] = func(service *native.NativeService) {
		original(service)
		service.Register(ont.INIT_NAME, func(service *native.NativeService) ([]byte, error) {
			contract := service.ContextRef.CurrentContext().ContractAddress
			amount := nutils.GenUInt64StorageItem(totalSupply)
			service.CacheDB.Put(ont.GenTotalSupplyKey(contract), amount.ToArray())
			service.CacheDB.Put(ont.GenBalanceKey(contract, holder), amount.ToArray())
			return nutils.BYTE_TRUE, nil
		})
	}
	return func() {
		native.Contracts[contractAddress] = original
	}
}

func execTxGasTest(tx *types.Transaction, database *ledger.Ledger) {
	//
	res_jit, err := database.GetStore().(*ledgerstore.LedgerStoreImp).PreExecuteContractWithParam(tx, ledgerstore.PrexecuteParam{
		JitMode:    true,
		WasmFactor: 1,
		MinGas:     false,
	})
	checkErr(err)

	res_inter, err := database.GetStore().(*ledgerstore.LedgerStoreImp).PreExecuteContractWithParam(tx, ledgerstore.PrexecuteParam{
		JitMode:    false,
		WasmFactor: 1,
		MinGas:     false,
	})
	checkErr(err)

	assertPreExecResultEqual(res_jit, res_inter)

	//
	res_jit, err = database.GetStore().(*ledgerstore.LedgerStoreImp).PreExecuteContractWithParam(tx, ledgerstore.PrexecuteParam{
		JitMode:    true,
		WasmFactor: config.DEFAULT_WASM_GAS_FACTOR,
		MinGas:     false,
	})
	checkErr(err)

	res_inter, err = database.GetStore().(*ledgerstore.LedgerStoreImp).PreExecuteContractWithParam(tx, ledgerstore.PrexecuteParam{
		JitMode:    false,
		WasmFactor: config.DEFAULT_WASM_GAS_FACTOR,
		MinGas:     false,
	})
	checkErr(err)
	assertPreExecResultEqual(res_jit, res_inter)
}

func executeAndSubmitBlock(database *ledger.Ledger, block *types.Block) error {
	result, err := database.ExecuteBlock(block)
	if err != nil {
		return err
	}
	return database.SubmitBlock(block, nil, result)
}

func execTxCheckRes(tx *types.Transaction, testCase common3.TestCase, database *ledger.Ledger, addr common.Address, acct *account.Account) {
	execTxGasTest(tx, database)
	res, err := database.PreExecuteContract(tx)
	checkErr(err)
	log.Infof("testcase consume gas: %d", res.Gas)
	height := database.GetCurrentBlockHeight()
	header, err := database.GetHeaderByHeight(height)
	checkErr(err)
	blockTime := header.Timestamp + 1

	execEnv := ExecEnv{Time: blockTime, Height: height + 1, Tx: tx, BlockHash: header.Hash(), Contract: addr}
	checkExecResult(testCase, res, execEnv)

	block, err := makeBlock(acct, []*types.Transaction{tx})
	checkErr(err)
	err = executeAndSubmitBlock(database, block)
	checkErr(err)
	log.Infof("execTxCheckRes success: %s", testCase.Method)
}

func main() {
	datadir := "testdata"
	err := os.RemoveAll(datadir)
	defer func() {
		_ = os.RemoveAll(datadir)
		_ = os.RemoveAll(log.PATH)
	}()
	checkErr(err)
	log.Trace("Node version: ", config.Version)

	acct := account.NewAccount("")
	testBookkeepers = GenAccounts(7)
	bookkeepers := make([]keypair.PublicKey, 0, len(testBookkeepers))
	for _, bookkeeper := range testBookkeepers {
		bookkeepers = append(bookkeepers, bookkeeper.PublicKey)
	}
	config.DefConfig.Genesis = newWasmTestGenesisConfig(bookkeepers)
	config.DefConfig.P2PNode.NetworkId = 3

	//Init event hub
	events.Init()

	restoreOnt := overrideNativeTokenInit(nutils.OntContractAddress, constants.ONT_TOTAL_SUPPLY, acct.Address)
	defer restoreOnt()
	restoreOng := overrideNativeTokenInit(nutils.OngContractAddress, constants.ONG_TOTAL_SUPPLY, acct.Address)
	defer restoreOng()

	log.Info("1. Loading the Ledger")
	genblock, err := genesis.BuildGenesisBlock(bookkeepers, config.DefConfig.Genesis)
	checkErr(err)
	database, err := ledger.InitLedger(datadir, 1000000, bookkeepers, genblock)
	checkErr(err)
	ledger.DefLedger = database

	log.Info("loading wasm contract")
	contract, err := LoadContracts(contractDir)
	checkErr(err)

	contract2, err := LoadContracts(contractDir2)
	checkErr(err)

	log.Infof("deploying %d wasm contracts", len(contract))
	deployContract(contract, acct, database)
	deployContract(contract2, acct, database)

	addrMap := make([]common3.ConAddr, 0)
	for _, item := range contract {
		file := item.File
		code := item.Contract
		conaddr := common3.ConAddr{
			File:    file,
			Address: common.AddressFromVmCode(code),
		}
		addrMap = append(addrMap, conaddr)
	}
	if true {
		bridgeWasm, bridge, wingErc20, wingOep4 := getBridgeContract(contract2)
		bridgeTest(bridgeWasm, bridge, wingOep4, wingErc20, database, acct)
	}

	testContext := common3.TestContext{
		Admin:   acct.Address,
		AddrMap: addrMap,
	}
	for _, item := range contract {
		file := item.File
		cont := item.Contract
		log.Infof("exacting testcase from %s", file)
		addr := common.AddressFromVmCode(cont)
		if strings.HasSuffix(file, ".avm") {
			testCases := GenNeoTextCaseTransaction(addr, database)
			for _, testCase := range testCases[0] { // only handle group 0 currently
				val, _ := json.Marshal(testCase)
				log.Info("executing testcase: ", string(val))
				tx, err := common3.GenNeoVMTransaction(testCase, addr, &testContext)
				checkErr(err)
				execTxCheckRes(tx, testCase, database, addr, acct)
			}
		} else if strings.HasSuffix(file, ".wasm") {
			testCases := ExactTestCase(cont)
			for _, testCase := range testCases[0] { // only handle group 0 currently
				val, _ := json.Marshal(testCase)
				log.Info("executing testcase: ", string(val))
				tx, err := common3.GenWasmTransaction(testCase, addr, &testContext)
				checkErr(err)

				execTxCheckRes(tx, testCase, database, addr, acct)
			}
		}
	}

	log.Info("contract test succeed")
}

type ExecEnv struct {
	Contract  common.Address
	Time      uint32
	Height    uint32
	Tx        *types.Transaction
	BlockHash common.Uint256
}

func checkExecResult(testCase common3.TestCase, result *store.PreExecResult, execEnv ExecEnv) {
	assertEq(result.State, byte(1))
	if execEnv.Tx.IsEipTx() {
		res := parseEthResult(testCase.Method, result.Result, testCase.JsonAbi)
		compareEthResult(res, testCase.Expect)
		return
	}
	ret := result.Result.(string)
	switch testCase.Method {
	case "timestamp":
		sink := common.NewZeroCopySink(nil)
		sink.WriteUint64(uint64(execEnv.Time))
		assertEq(ret, hex.EncodeToString(sink.Bytes()))
	case "block_height":
		sink := common.NewZeroCopySink(nil)
		sink.WriteUint32(uint32(execEnv.Height))
		assertEq(ret, hex.EncodeToString(sink.Bytes()))
	case "self_address", "entry_address":
		assertEq(ret, hex.EncodeToString(execEnv.Contract[:]))
	case "caller_address":
		assertEq(ret, hex.EncodeToString(common.ADDRESS_EMPTY[:]))
	case "current_txhash":
		hash := execEnv.Tx.Hash()
		assertEq(ret, hex.EncodeToString(hash[:]))
	case "current_blockhash":
		assertEq(ret, hex.EncodeToString(execEnv.BlockHash[:]))
	//case "sha256":
	//	let data :&[u8]= source.read().unwrap();
	//	sink.write(runtime::sha256(&data))
	//}
	default:
		if len(testCase.Expect) != 0 {
			expect, err := utils.ParseParams(testCase.Expect)
			checkErr(err)
			if execEnv.Tx.TxType == types.InvokeNeo {
				val := buildNeoVmValueFromExpect(expect)
				cv, _, err := val.ConvertNeoVmValueHexString()
				checkErr(err)
				assertEq(cv, result.Result)
			} else if execEnv.Tx.TxType == types.InvokeWasm {
				exp, err := utils2.BuildWasmContractParam(expect)
				checkErr(err)
				assertEq(ret, hex.EncodeToString(exp))
			} else {
				panic("error tx type")
			}
		}
		if len(testCase.Notify) != 0 {
			js, _ := json.Marshal(result.Notify)
			assertEq(true, strings.Contains(string(js), testCase.Notify))
		}
	}
}

func compareEthResult(result interface{}, expect string) {
	res := strings.Split(expect, ":")
	switch res[0] {
	case "int":
		data := result.(*big.Int)
		exp, err := strconv.ParseUint(res[1], 10, 64)
		checkErr(err)
		if data.Uint64() != exp {
			panic(data)
		}
	case "bool":
		data := result.(bool)
		if res[1] == "true" {
			if !data {
				panic(data)
			}
		} else {
			if data {
				panic(data)
			}
		}
	}
}

func buildNeoVmValueFromExpect(expectlist []interface{}) *vmtypes.VmValue {
	if len(expectlist) > 1 {
		panic("only support return one value")
	}
	expect := expectlist[0]

	switch expect.(type) {
	case string:
		val, err := vmtypes.VmValueFromBytes([]byte(expect.(string)))
		if err != nil {
			panic(err)
		}
		return &val
	case []byte:
		val, err := vmtypes.VmValueFromBytes(expect.([]byte))
		if err != nil {
			panic(err)
		}
		return &val
	case int64:
		val := vmtypes.VmValueFromInt64(expect.(int64))
		return &val
	case bool:
		val := vmtypes.VmValueFromBool(expect.(bool))
		return &val
	case common.Address:
		addr := expect.(common.Address)
		val, err := vmtypes.VmValueFromBytes(addr[:])
		if err != nil {
			panic(err)
		}
		return &val
	default:
		fmt.Printf("unspport param type %s", reflect.TypeOf(expect))
		panic("unspport param type")
	}
}

func GenAccounts(num int) []*account.Account {
	var accounts []*account.Account
	for i := 0; i < num; i++ {
		acc := account.NewAccount("")
		accounts = append(accounts, acc)
	}
	return accounts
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
	for _, bookkeeper := range bookkeepers {
		pubKey := keypair.SerializePublicKey(bookkeeper)
		sig, ok := sigByPubKey[string(pubKey)]
		if !ok {
			return nil, fmt.Errorf("missing signature for bookkeeper %s", hex.EncodeToString(pubKey))
		}
		block.Header.SigData = append(block.Header.SigData, sig)
	}
	return block, nil
}

func assertEq(a interface{}, b interface{}) {
	if reflect.DeepEqual(a, b) == false {
		panic(fmt.Sprintf("not equal: a= %v, b=%v", a, b))
	}
}

func JsonString(v interface{}) string {
	buf, err := json.MarshalIndent(v, "", "  ")
	checkErr(err)

	return string(buf)
}

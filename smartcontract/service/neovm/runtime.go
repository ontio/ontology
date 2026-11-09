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

package neovm

import (
	"fmt"

	"github.com/ontio/ontology-crypto/keypair"
	"github.com/ontio/ontology/common"
	"github.com/ontio/ontology/common/config"
	"github.com/ontio/ontology/common/log"
	"github.com/ontio/ontology/core/signature"
	"github.com/ontio/ontology/core/types"
	"github.com/ontio/ontology/errors"
	"github.com/ontio/ontology/smartcontract/event"
	vm "github.com/ontio/ontology/vm/neovm"
	vmtypes "github.com/ontio/ontology/vm/neovm/types"
)

const MAX_RUNTIME_NOTIFICATIONS = 1024

// HeaderGetNextConsensus put current block time to vm stack
func RuntimeGetTime(service *NeoVmService, engine *vm.Executor) error {
	return engine.EvalStack.PushInt64(int64(service.Time))
}

// RuntimeCheckWitness provide check permissions service
// If param address isn't exist in authorization list, check fail
func RuntimeCheckWitness(service *NeoVmService, engine *vm.Executor) error {
	data, err := engine.EvalStack.PopAsBytes()
	if err != nil {
		return err
	}
	var result bool
	if len(data) == 20 {
		address, err := common.AddressParseFromBytes(data)
		if err != nil {
			return err
		}
		result = service.ContextRef.CheckWitness(address)
	} else {
		pk, err := keypair.DeserializePublicKey(data)
		if err != nil {
			return errors.NewDetailErr(err, errors.ErrNoCode, "[RuntimeCheckWitness] data invalid.")
		}
		result = service.ContextRef.CheckWitness(types.AddressFromPubKey(pk))
	}

	return engine.EvalStack.PushBool(result)
}

func RuntimeSerialize(service *NeoVmService, engine *vm.Executor) error {
	val, err := engine.EvalStack.Pop()
	if err != nil {
		return err
	}
	sink := new(common.ZeroCopySink)
	err = val.Serialize(sink)
	if err != nil {
		return err
	}
	return engine.EvalStack.PushBytes(sink.Bytes())
}

// TODO check consistency with original implementation
func RuntimeDeserialize(service *NeoVmService, engine *vm.Executor) error {
	data, err := engine.EvalStack.PopAsBytes()
	if err != nil {
		return fmt.Errorf("[RuntimeDeserialize] PopAsBytes error: %s", err)
	}
	source := common.NewZeroCopySource(data)
	vmValue := vmtypes.VmValue{}
	if service.Height >= config.GetExecutionAuditFixHeight() {
		if !service.ContextRef.CheckUseGas((uint64(len(data)) + 1023) / 1024 * DESERIALIZE_GAS_PER_KB) {
			return ERR_GAS_INSUFFICIENT
		}
	}
	err = vmValue.Deserialize(source)
	if err != nil {
		return fmt.Errorf("[RuntimeDeserialize] Deserialize error: %s", err)
	}
	if source.Len() != 0 {
		return fmt.Errorf("[RuntimeDeserialize] trailing bytes")
	}
	return engine.EvalStack.Push(vmValue)
}

func RuntimeVerifyMutiSig(service *NeoVmService, engine *vm.Executor) error {
	data, err := engine.EvalStack.PopAsBytes()
	if err != nil {
		return err
	}
	arr1, err := engine.EvalStack.PopAsArray()
	if err != nil {
		return err
	}
	pks := make([]keypair.PublicKey, 0, len(arr1.Data))
	for i := 0; i < len(arr1.Data); i++ {
		value, err := arr1.Data[i].AsBytes()
		if err != nil {
			return err
		}
		pk, err := keypair.DeserializePublicKey(value)
		if err != nil {
			return err
		}
		pks = append(pks, pk)
	}

	m, err := engine.EvalStack.PopAsInt64()
	if err != nil {
		return err
	}
	if m > int64(len(pks)) || m <= 0 {
		return fmt.Errorf("runtime verify multisig error: wrong m %d", m)

	}
	arr2, err := engine.EvalStack.PopAsArray()
	if err != nil {
		return err
	}
	signs := make([][]byte, 0, len(arr2.Data))
	for i := 0; i < len(arr2.Data); i++ {
		value, err := arr2.Data[i].AsBytes()
		if err != nil {
			return err
		}
		signs = append(signs, value)
	}
	if service.Height >= config.GetExecutionAuditFixHeight() {
		if !service.ContextRef.CheckUseGas(VerifyMultiSigAttemptGas(uint64(len(pks)), uint64(m))) {
			return ERR_GAS_INSUFFICIENT
		}
	}
	err = signature.VerifyMultiSignature(data, pks, int(m), signs)
	return engine.EvalStack.PushBool(err == nil)
}

// RuntimeNotify put smart contract execute event notify to notifications
func RuntimeNotify(service *NeoVmService, engine *vm.Executor) error {
	if len(service.Notifications) >= MAX_RUNTIME_NOTIFICATIONS {
		return fmt.Errorf("runtime notify count exceeds maximum %d", MAX_RUNTIME_NOTIFICATIONS)
	}
	item, err := engine.EvalStack.Pop()
	if err != nil {
		return err
	}

	context := service.ContextRef.CurrentContext()
	states, size, err := item.ConvertNeoVmValueHexString()
	if err != nil {
		return err
	}
	if service.Height >= config.GetExecutionAuditFixHeight() {
		if !service.ContextRef.CheckUseGas(notifyGas(size)) {
			return ERR_GAS_INSUFFICIENT
		}
	}
	service.Notifications = append(service.Notifications, &event.NotifyEventInfo{ContractAddress: context.ContractAddress, States: states, Size: size})
	return nil
}

func notifyGas(size uint64) uint64 {
	return (size + 1023) / 1024 * NOTIFY_GAS_PER_KB
}

// RuntimeLog push smart contract execute event log to client
func RuntimeLog(service *NeoVmService, engine *vm.Executor) error {
	sitem, err := engine.EvalStack.Peek(0)
	if err != nil {
		return err
	}
	item, err := engine.EvalStack.PopAsBytes()
	if err != nil {
		return err
	}
	context := service.ContextRef.CurrentContext()
	txHash := service.Tx.Hash()
	if !service.PreExec {
		PushSmartCodeEvent(txHash, 0, types.ACTION_EVENT_LOG, &event.LogEventArgs{TxHash: txHash, ContractAddress: context.ContractAddress, Message: string(item)})
	}

	scv := sitem.Dump()
	log.Debugf("[NeoContract]Debug:%s\n", scv)
	return nil
}

func RuntimeGetTrigger(service *NeoVmService, engine *vm.Executor) error {
	return engine.EvalStack.PushInt64(int64(0))
}

func RuntimeBase58ToAddress(service *NeoVmService, engine *vm.Executor) error {
	item, err := engine.EvalStack.PopAsBytes()
	if err != nil {
		return err
	}
	address, err := common.AddressFromBase58(string(item))
	if err != nil {
		return err
	}
	return engine.EvalStack.PushBytes(address[:])
}

func RuntimeAddressToBase58(service *NeoVmService, engine *vm.Executor) error {
	item, err := engine.EvalStack.PopAsBytes()
	if err != nil {
		return err
	}
	address, err := common.AddressParseFromBytes(item)
	if err != nil {
		return err
	}
	return engine.EvalStack.PushBytes([]byte(address.ToBase58()))
}

func RuntimeGetCurrentBlockHash(service *NeoVmService, engine *vm.Executor) error {
	return engine.EvalStack.PushBytes(service.BlockHash.ToArray())
}

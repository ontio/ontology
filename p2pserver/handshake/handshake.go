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
package handshake

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net"
	"time"

	"github.com/blang/semver"
	common2 "github.com/ontio/ontology/common"
	"github.com/ontio/ontology/core/signature"
	"github.com/ontio/ontology/p2pserver/common"
	"github.com/ontio/ontology/p2pserver/message/types"
	"github.com/ontio/ontology/p2pserver/peer"
)

var HANDSHAKE_DURATION = 10 * time.Second // handshake time can not exceed this duration, or will treat as attack.

const (
	peerSignatureMinVersion   = "3.4.0"
	peerVersionTimestampDrift = 10 * time.Second
)

func HandshakeClient(info *peer.PeerInfo, selfId *common.PeerKeyId, conn net.Conn) (*peer.PeerInfo, error) {
	version, err := newVersion(info)
	if err != nil {
		return nil, err
	}
	if err := conn.SetDeadline(time.Now().Add(HANDSHAKE_DURATION)); err != nil {
		return nil, err
	}
	defer func() {
		_ = conn.SetDeadline(time.Time{}) //reset back
	}()

	// 1. sendMsg version
	err = sendMsg(conn, version)
	if err != nil {
		return nil, err
	}

	// 2. read version
	msg, _, err := types.ReadMessage(conn)
	if err != nil {
		return nil, err
	}
	receivedVersion, ok := msg.(*types.Version)
	if !ok {
		return nil, fmt.Errorf("expected version message, but got message type: %s", msg.CmdType())
	}

	needSignature := usePeerSignature(info.SoftVersion, receivedVersion.P.SoftVersion)
	if needSignature && !isVersionTimestampFresh(receivedVersion.P.TimeStamp) {
		return nil, fmt.Errorf("peer version timestamp is stale")
	}
	update, err := newPeerKeyUpdate(selfId, receivedVersion.P.Nonce, receivedVersion.P.TimeStamp, needSignature)
	if err != nil {
		return nil, err
	}
	// 3. update kadId
	err = sendMsg(conn, update)
	if err != nil {
		return nil, err
	}
	// 4. read kadkeyid
	msg, _, err = types.ReadMessage(conn)
	if err != nil {
		return nil, err
	}
	kadKeyId, ok := msg.(*types.UpdatePeerKeyId)
	if !ok {
		return nil, fmt.Errorf("handshake failed, expect kad id message, got %s", msg.CmdType())
	}
	if needSignature {
		if err := verifyPeerKeyUpdate(kadKeyId, version.P.Nonce, version.P.TimeStamp); err != nil {
			return nil, err
		}
	}
	kid := kadKeyId.KadKeyId.Id

	// 5. sendMsg ack
	err = sendMsg(conn, &types.VerACK{})
	if err != nil {
		return nil, err
	}

	msg, _, err = types.ReadMessage(conn)
	if err != nil {
		return nil, err
	}

	// 6. receive verack
	if _, ok := msg.(*types.VerACK); !ok {
		return nil, fmt.Errorf("handshake failed, expect verack message, got %s", msg.CmdType())
	}

	return createPeerInfo(receivedVersion, kid, conn.RemoteAddr().String()), nil
}

func HandshakeServer(info *peer.PeerInfo, selfId *common.PeerKeyId, conn net.Conn) (*peer.PeerInfo, error) {
	ver, err := newVersion(info)
	if err != nil {
		return nil, err
	}
	if err := conn.SetDeadline(time.Now().Add(HANDSHAKE_DURATION)); err != nil {
		return nil, err
	}
	defer func() {
		_ = conn.SetDeadline(time.Time{}) //reset back
	}()

	// 1. read version
	msg, _, err := types.ReadMessage(conn)
	if err != nil {
		return nil, fmt.Errorf("[HandshakeServer] ReadMessage failed, error: %s", err)
	}
	if msg.CmdType() != common.VERSION_TYPE {
		return nil, fmt.Errorf("[HandshakeServer] expected version message")
	}
	version := msg.(*types.Version)

	// 2. sendMsg version
	err = sendMsg(conn, ver)
	if err != nil {
		return nil, err
	}

	// 3. read update kadkey id
	msg, _, err = types.ReadMessage(conn)
	if err != nil {
		return nil, fmt.Errorf("[HandshakeServer] ReadMessage failed, error: %s", err)
	}
	kadkeyId, ok := msg.(*types.UpdatePeerKeyId)
	if !ok {
		return nil, fmt.Errorf("[HandshakeServer] expected update kadkeyid message")
	}
	needSignature := usePeerSignature(info.SoftVersion, version.P.SoftVersion)
	if needSignature {
		if !isVersionTimestampFresh(version.P.TimeStamp) {
			return nil, fmt.Errorf("peer version timestamp is stale")
		}
		if err := verifyPeerKeyUpdate(kadkeyId, ver.P.Nonce, ver.P.TimeStamp); err != nil {
			return nil, err
		}
	}
	kid := kadkeyId.KadKeyId.Id
	// 4. sendMsg update kadkey id
	update, err := newPeerKeyUpdate(selfId, version.P.Nonce, version.P.TimeStamp, needSignature)
	if err != nil {
		return nil, err
	}
	err = sendMsg(conn, update)
	if err != nil {
		return nil, err
	}

	// 5. read version ack
	msg, _, err = types.ReadMessage(conn)
	if err != nil {
		return nil, fmt.Errorf("[HandshakeServer] ReadMessage failed, error: %s", err)
	}
	if msg.CmdType() != common.VERACK_TYPE {
		return nil, fmt.Errorf("[HandshakeServer] expected version ack message")
	}

	// 6. sendMsg ack
	err = sendMsg(conn, &types.VerACK{})
	if err != nil {
		return nil, err
	}

	return createPeerInfo(version, kid, conn.RemoteAddr().String()), nil
}

func sendMsg(conn net.Conn, msg types.Message) error {
	sink := common2.NewZeroCopySink(nil)
	types.WriteMessage(sink, msg)
	_, err := conn.Write(sink.Bytes())
	if err != nil {
		return fmt.Errorf("[handshake]error sending messge to %s :%s", conn.RemoteAddr().String(), err.Error())
	}

	return nil
}

func createPeerInfo(version *types.Version, kid common.PeerId, addr string) *peer.PeerInfo {
	return peer.NewPeerInfo(kid, version.P.Version, version.P.Services, version.P.Relay != 0, version.P.HttpInfoPort,
		version.P.SyncPort, version.P.StartHeight, version.P.SoftVersion, addr)
}

func newVersion(peerInfo *peer.PeerInfo) (*types.Version, error) {
	nonce, err := randomNonce()
	if err != nil {
		return nil, err
	}
	var version types.Version
	version.P = types.VersionPayload{
		Version:      peerInfo.Version,
		Services:     peerInfo.Services,
		SyncPort:     peerInfo.Port,
		Nonce:        nonce,
		IsConsensus:  false,
		HttpInfoPort: peerInfo.HttpInfoPort,
		StartHeight:  peerInfo.Height(),
		TimeStamp:    time.Now().UnixNano(),
		SoftVersion:  peerInfo.SoftVersion,
	}

	if peerInfo.Relay {
		version.P.Relay = 1
	} else {
		version.P.Relay = 0
	}
	if peerInfo.HttpInfoPort > 0 {
		version.P.Cap[common.HTTP_INFO_FLAG] = 0x01
	} else {
		version.P.Cap[common.HTTP_INFO_FLAG] = 0x00
	}

	return &version, nil
}

func randomNonce() (uint64, error) {
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(nonce[:]), nil
}

// TODO: remove the legacy unsigned handshake path in the next release.
func usePeerSignature(localVersion, remoteVersion string) bool {
	min, err := semver.ParseTolerant(peerSignatureMinVersion)
	if err != nil {
		panic(err)
	}
	local, err := semver.ParseTolerant(localVersion)
	if err != nil || local.LT(min) {
		return false
	}
	remote, err := semver.ParseTolerant(remoteVersion)
	return err == nil && !remote.LT(min)
}

func newPeerKeyUpdate(selfId *common.PeerKeyId, remoteNonce uint64, remoteTimestamp int64,
	sign bool) (*types.UpdatePeerKeyId, error) {
	update := &types.UpdatePeerKeyId{KadKeyId: selfId}
	if !sign {
		return update, nil
	}
	data := peerSignatureData(selfId.Id, remoteNonce, remoteTimestamp)
	sig, err := selfId.Sign(data)
	if err != nil {
		return nil, fmt.Errorf("sign peer handshake: %w", err)
	}
	update.Signature = sig
	return update, nil
}

func verifyPeerKeyUpdate(update *types.UpdatePeerKeyId, localNonce uint64, localTimestamp int64) error {
	if update == nil || update.KadKeyId == nil {
		return fmt.Errorf("missing peer key id")
	}
	if update.Signature == nil {
		return fmt.Errorf("missing peer identity signature")
	}
	data := peerSignatureData(update.KadKeyId.Id, localNonce, localTimestamp)
	if err := signature.Verify(update.KadKeyId.PublicKey, data, update.Signature); err != nil {
		return fmt.Errorf("verify peer identity signature: %w", err)
	}
	return nil
}

func peerSignatureData(peerId common.PeerId, nonce uint64, timestamp int64) []byte {
	sink := common2.NewZeroCopySink(nil)
	peerId.Serialization(sink)
	sink.WriteUint64(nonce)
	sink.WriteInt64(timestamp)
	return sink.Bytes()
}

func isVersionTimestampFresh(timestamp int64) bool {
	now := time.Now().UnixNano()
	window := int64(peerVersionTimestampDrift)
	return timestamp >= now-window && timestamp <= now+window
}

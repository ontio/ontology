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
	"math/rand"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/ontio/ontology/p2pserver/common"
	"github.com/ontio/ontology/p2pserver/message/types"
	"github.com/ontio/ontology/p2pserver/peer"
	"github.com/stretchr/testify/assert"
)

func init() {
	common.Difficulty = 1
	HANDSHAKE_DURATION = 1 * time.Second
}

type Node struct {
	Id   *common.PeerKeyId
	Info *peer.PeerInfo
	Conn net.Conn
}

func NewNode(conn net.Conn) Node {
	node := Node{
		Id:   common.RandPeerKeyId(),
		Info: &peer.PeerInfo{},
		Conn: conn,
	}
	node.Info.Id = node.Id.Id
	node.Info.SoftVersion = "v1.9.0-beta"

	return node
}

func NewPair() (client Node, server Node) {
	c, s := net.Pipe()

	client = NewNode(c)
	server = NewNode(s)
	return
}

func TestHandshakeNormal(t *testing.T) {
	client, server := NewPair()
	versions := []string{"v1.8.0", "v1.9.0", "v3.4.0", "v3.4.1", "v4.0.0"}

	for i := 0; i < 100; i++ {
		client.Info.SoftVersion = versions[rand.Intn(len(versions))]
		server.Info.SoftVersion = versions[rand.Intn(len(versions))]

		wg := sync.WaitGroup{}
		wg.Add(2)
		result := make([]struct {
			info [2]*peer.PeerInfo
			err  error
		}, 2)
		go func() {
			info, err := HandshakeClient(client.Info, client.Id, client.Conn)
			result[0].err = err
			result[0].info = [2]*peer.PeerInfo{info, server.Info}
			wg.Done()
		}()
		go func() {
			info, err := HandshakeServer(server.Info, server.Id, server.Conn)
			result[1].err = err
			result[1].info = [2]*peer.PeerInfo{info, client.Info}
			wg.Done()
		}()
		wg.Wait()

		for _, res := range result {
			assert.Nil(t, res.err)
			assert.Equal(t, res.info[0].Id.ToUint64(), res.info[1].Id.ToUint64())
		}
	}
}

func TestHandshakeTimeout(t *testing.T) {
	client, _ := NewPair()

	_, err := HandshakeClient(client.Info, client.Id, client.Conn)
	assert.NotNil(t, err)
	assert.Contains(t, err.Error(), "i/o timeout") // golang 1.5 error msg changed
}

func TestHandshakeWrongMsg(t *testing.T) {
	client, server := NewPair()
	go func() {
		err := sendMsg(client.Conn, &types.Addr{})
		assert.Nil(t, err)
	}()

	_, err := HandshakeServer(server.Info, server.Id, server.Conn)
	assert.NotNil(t, err)
	assert.Contains(t, err.Error(), "expected version message")
}

func TestPeerIdentitySignature(t *testing.T) {
	key := common.RandPeerKeyId()
	const nonce = uint64(123456)
	timestamp := time.Now().UnixNano()

	update, err := newPeerKeyUpdate(key, nonce, timestamp, true)
	assert.NoError(t, err)
	assert.NoError(t, verifyPeerKeyUpdate(update, nonce, timestamp))
	assert.Error(t, verifyPeerKeyUpdate(update, nonce+1, timestamp))
	assert.Error(t, verifyPeerKeyUpdate(update, nonce, timestamp+1))

	update.Signature[0] ^= 0xff
	assert.Error(t, verifyPeerKeyUpdate(update, nonce, timestamp))
}

func TestPeerVersionTimestampFreshness(t *testing.T) {
	assert.True(t, isVersionTimestampFresh(time.Now().UnixNano()))
	assert.True(t, isVersionTimestampFresh(time.Now().Add(-9*time.Second).UnixNano()))
	assert.False(t, isVersionTimestampFresh(time.Now().Add(-11*time.Second).UnixNano()))
}

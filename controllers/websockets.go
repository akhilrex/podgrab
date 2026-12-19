package controllers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type EnqueuePayload struct {
	ItemIds   []string `json:"itemIds"`
	PodcastId string   `json:"podcastId"`
	TagIds    []string `json:"tagIds"`
}

var wsupgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
}

const (
	// Time allowed to write a message to a client.
	wsWriteWait = 10 * time.Second
	// A client that hasn't answered a ping within this time is dropped.
	wsPongWait = 70 * time.Second
	// How often clients are pinged. Must be shorter than wsPongWait.
	wsPingPeriod = 30 * time.Second
	// Largest message accepted from a client.
	wsMaxMessageSize = 64 * 1024
)

// Every page of the UI opens a websocket. Before, these maps were read and
// written from every connection's goroutine and from the broadcast goroutine
// with no lock (Go aborts the whole process on concurrent map writes), and a
// connection that went away without closing cleanly (a phone going to sleep, a
// laptop lid closing) was never detected, so its goroutine stayed forever.
var (
	wsMu           sync.Mutex
	activePlayers  = make(map[*websocket.Conn]string)
	allConnections = make(map[*websocket.Conn]string)
)

var broadcast = make(chan Message, 64) // broadcast channel

type Message struct {
	Identifier  string          `json:"identifier"`
	MessageType string          `json:"messageType"`
	Payload     string          `json:"payload"`
	Connection  *websocket.Conn `json:"-"`
}

func Wshandler(w http.ResponseWriter, r *http.Request) {
	conn, err := wsupgrader.Upgrade(w, r, nil)
	if err != nil {
		fmt.Printf("Failed to set websocket upgrade: %+v\n", err)
		return
	}
	defer conn.Close()

	conn.SetReadLimit(wsMaxMessageSize)
	conn.SetReadDeadline(time.Now().Add(wsPongWait))
	conn.SetPongHandler(func(string) error {
		conn.SetReadDeadline(time.Now().Add(wsPongWait))
		return nil
	})

	// Browsers answer pings automatically. WriteControl may be called
	// concurrently with the other write methods, so this is safe alongside
	// the broadcast goroutine.
	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(wsPingPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(wsWriteWait)); err != nil {
					conn.Close()
					return
				}
			}
		}
	}()

	for {
		var mess Message
		err := conn.ReadJSON(&mess)
		if err != nil {
			wsMu.Lock()
			playerId, isPlayer := activePlayers[conn]
			delete(activePlayers, conn)
			delete(allConnections, conn)
			wsMu.Unlock()
			if isPlayer {
				broadcast <- Message{
					MessageType: "PlayerRemoved",
					Identifier:  playerId,
				}
			}
			break
		}
		// Any message from the client also shows it is still there.
		conn.SetReadDeadline(time.Now().Add(wsPongWait))
		mess.Connection = conn
		wsMu.Lock()
		allConnections[conn] = mess.Identifier
		wsMu.Unlock()
		broadcast <- mess
	}
}

// Only HandleWebsocketMessages calls this, so there is never more than one
// writer per connection (gorilla/websocket requires that).
func wsSend(conn *websocket.Conn, msg Message) {
	conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
	if err := conn.WriteJSON(msg); err != nil {
		// Closing makes the connection's read loop fail and clean up.
		conn.Close()
	}
}

func snapshotConnections() []*websocket.Conn {
	wsMu.Lock()
	defer wsMu.Unlock()
	conns := make([]*websocket.Conn, 0, len(allConnections))
	for connection := range allConnections {
		conns = append(conns, connection)
	}
	return conns
}

func findPlayer(identifier string) *websocket.Conn {
	wsMu.Lock()
	defer wsMu.Unlock()
	for connection, id := range activePlayers {
		if identifier == id {
			return connection
		}
	}
	return nil
}

func HandleWebsocketMessages() {
	for {
		// Grab the next message from the broadcast channel
		msg := <-broadcast
		handleWebsocketMessage(msg)
	}
}

func handleWebsocketMessage(msg Message) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println("Recovered in websocket handler:", r)
		}
	}()

	switch msg.MessageType {
	case "RegisterPlayer":
		wsMu.Lock()
		activePlayers[msg.Connection] = msg.Identifier
		wsMu.Unlock()
		for _, connection := range snapshotConnections() {
			wsSend(connection, Message{
				Identifier:  msg.Identifier,
				MessageType: "PlayerExists",
			})
		}
		fmt.Println("Player Registered")
	case "PlayerRemoved":
		for _, connection := range snapshotConnections() {
			wsSend(connection, Message{
				Identifier:  msg.Identifier,
				MessageType: "NoPlayer",
			})
		}
		fmt.Println("Player Removed")
	case "Enqueue":
		var payload EnqueuePayload
		err := json.Unmarshal([]byte(msg.Payload), &payload)
		if err == nil {
			player := findPlayer(msg.Identifier)
			if player != nil {
				items := getItemsToPlay(payload.ItemIds, payload.PodcastId, payload.TagIds)
				payloadStr, err := json.Marshal(items)
				if err == nil {
					wsSend(player, Message{
						Identifier:  msg.Identifier,
						MessageType: "Enqueue",
						Payload:     string(payloadStr),
					})
				}
			}
		} else {
			fmt.Println(err.Error())
		}
	case "Register":
		if findPlayer(msg.Identifier) == nil {
			wsSend(msg.Connection, Message{
				Identifier:  msg.Identifier,
				MessageType: "NoPlayer",
			})
		} else {
			wsSend(msg.Connection, Message{
				Identifier:  msg.Identifier,
				MessageType: "PlayerExists",
			})
		}
	}
}

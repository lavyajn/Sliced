package main

import (
	"log"
	"net/http"
	"sync"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

type Client struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

var (
	clients   = make(map[*Client]bool)
	clientsMu sync.Mutex
)

func handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Println("Upgrade error:", err)
		return
	}
	client := &Client{conn: conn}

	clientsMu.Lock()
	clients[client] = true
	clientsMu.Unlock()
	log.Printf("Peer connected (%s). Total peers: %d", r.RemoteAddr, len(clients))

	defer func() {
		clientsMu.Lock()
		delete(clients, client)
		clientsMu.Unlock()
		conn.Close()
		log.Printf("Peer disconnected (%s)", r.RemoteAddr)
	}()

	for {
		msgType, msg, err := conn.ReadMessage()
		if err != nil {
			break
		}

		// Broadcast signaling message (SDP / ICE tagged with path) to all other peers
		clientsMu.Lock()
		for c := range clients {
			if c != client {
				c.mu.Lock()
				_ = c.conn.WriteMessage(msgType, msg)
				c.mu.Unlock()
			}
		}
		clientsMu.Unlock()
	}
}

func main() {
	http.HandleFunc("/ws", handleWS)
	addr := ":8080"
	log.Println("Multipath Signaling Server listening on", addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}

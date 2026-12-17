package agentgw

import (
	"encoding/json"
	"sync"

	"github.com/maxb1906/regie/proto"
)

// Stream : flux bidirectionnel multiplexé sur la connexion d'un agent.
type Stream struct {
	ID        string
	MachineID string
	hub       *Hub
	// Recv reçoit les données de l'agent ; fermé à la fin du flux.
	Recv   chan []byte
	mu     sync.Mutex
	closed bool
	Reason string
}

// deliver pousse des données sans jamais écrire dans un canal fermé.
func (s *Stream) deliver(b []byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return true
	}
	select {
	case s.Recv <- b:
		return true
	default:
		return false
	}
}

// OpenStream ouvre un flux du type donné (ex. proto.StreamShell).
func (h *Hub) OpenStream(machineID, kind string, params any) (*Stream, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	s := &Stream{ID: proto.NewID(), MachineID: machineID, hub: h, Recv: make(chan []byte, 512)}
	h.smu.Lock()
	h.streams[s.ID] = s
	h.smu.Unlock()
	if err := h.SendTyped(machineID, proto.TypeStreamOpen, proto.StreamOpen{StreamID: s.ID, Kind: kind, Params: raw}); err != nil {
		h.removeStream(s.ID)
		return nil, err
	}
	return s, nil
}

// Write envoie des octets à l'agent.
func (s *Stream) Write(b []byte) error {
	return s.hub.SendTyped(s.MachineID, proto.TypeStreamData, proto.StreamData{StreamID: s.ID, Data: b})
}

// Resize transmet la taille du terminal.
func (s *Stream) Resize(cols, rows int) error {
	return s.hub.SendTyped(s.MachineID, proto.TypeStreamData, proto.StreamData{StreamID: s.ID, Control: "resize", Cols: cols, Rows: rows})
}

// Close ferme le flux des deux côtés.
func (s *Stream) Close() {
	_ = s.hub.SendTyped(s.MachineID, proto.TypeStreamClose, proto.StreamClose{StreamID: s.ID})
	s.hub.removeStream(s.ID)
	s.finish("fermé par le serveur")
}

func (s *Stream) finish(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		s.Reason = reason
		close(s.Recv)
	}
}

func (h *Hub) removeStream(id string) {
	h.smu.Lock()
	delete(h.streams, id)
	h.smu.Unlock()
}

func (h *Hub) routeStream(machineID string, env proto.Envelope) {
	switch env.Type {
	case proto.TypeStreamData:
		var d proto.StreamData
		if env.Decode(&d) != nil {
			return
		}
		h.smu.Lock()
		s := h.streams[d.StreamID]
		h.smu.Unlock()
		if s == nil || s.MachineID != machineID {
			return
		}
		if !s.deliver(d.Data) {
			// Consommateur trop lent : on coupe plutôt que de bloquer le hub.
			h.removeStream(s.ID)
			s.finish("débit trop élevé")
			_ = h.SendTyped(machineID, proto.TypeStreamClose, proto.StreamClose{StreamID: s.ID, Reason: "overflow"})
		}
	case proto.TypeStreamClose:
		var c proto.StreamClose
		if env.Decode(&c) != nil {
			return
		}
		h.smu.Lock()
		s := h.streams[c.StreamID]
		if s != nil && s.MachineID == machineID {
			delete(h.streams, c.StreamID)
		}
		h.smu.Unlock()
		if s != nil && s.MachineID == machineID {
			s.finish(c.Reason)
		}
	}
}

func (h *Hub) closeStreamsOf(machineID string) {
	h.smu.Lock()
	var list []*Stream
	for id, s := range h.streams {
		if s.MachineID == machineID {
			list = append(list, s)
			delete(h.streams, id)
		}
	}
	h.smu.Unlock()
	for _, s := range list {
		s.finish("agent déconnecté")
	}
}

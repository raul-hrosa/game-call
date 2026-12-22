package reconcile

import (
	"context"

	"videocall/internal/lkroom"
)

// RoomLister devolve os nomes das salas a consultar.
type RoomLister func(ctx context.Context) ([]string, error)

// StaticRooms devolve um RoomLister de lista fixa.
func StaticRooms(rooms ...string) RoomLister {
	return func(context.Context) ([]string, error) { return rooms, nil }
}

type liveKitRoster struct {
	client *lkroom.Client
	rooms  RoomLister
}

// NewLiveKitRoster devolve um Roster que lista, pela API de administração do
// LiveKit, os participantes de todas as salas de rooms. url pode ser ws(s):// ou
// http(s)://. Se uma das salas falhar a lista inteira falha: uma lista parcial
// faria a reconciliação fechar sessões de gente que está na sala que faltou.
func NewLiveKitRoster(url, apiKey, secret string, rooms RoomLister) Roster {
	return &liveKitRoster{client: lkroom.New(url, apiKey, secret), rooms: rooms}
}

func (l *liveKitRoster) Identities(ctx context.Context) ([]string, error) {
	rooms, err := l.rooms(ctx)
	if err != nil {
		return nil, err
	}
	var all []string
	for _, room := range rooms {
		ids, err := l.client.Identities(ctx, room)
		if err != nil {
			return nil, err
		}
		all = append(all, ids...)
	}
	return all, nil
}

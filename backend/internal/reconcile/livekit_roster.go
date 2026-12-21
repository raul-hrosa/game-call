package reconcile

import (
	"context"
	"errors"
	"fmt"

	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/twitchtv/twirp"
)

// Este é o único arquivo do projeto que conhece o SDK de servidor do LiveKit.

type liveKitRoster struct {
	client *lksdk.RoomServiceClient
	room   string
}

// NewLiveKitRoster devolve um Roster que lista os participantes de room pela API
// de administração do LiveKit. url pode ser ws(s):// ou http(s)://.
func NewLiveKitRoster(url, apiKey, secret, room string) Roster {
	return &liveKitRoster{client: lksdk.NewRoomServiceClient(url, apiKey, secret), room: room}
}

func (l *liveKitRoster) Identities(ctx context.Context) ([]string, error) {
	res, err := l.client.ListParticipants(ctx, &livekit.ListParticipantsRequest{Room: l.room})
	if err != nil {
		var te twirp.Error
		if errors.As(err, &te) && te.Code() == twirp.NotFound {
			return nil, nil // a sala ainda não existe: ninguém está nela
		}
		return nil, fmt.Errorf("listar participantes da sala: %w", err)
	}
	ids := make([]string, 0, len(res.Participants))
	for _, p := range res.Participants {
		if id := p.GetIdentity(); id != "" {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

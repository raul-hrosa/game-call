// Package lkroom fala com a API de administração de salas do LiveKit: listar
// quem está numa sala e encerrá-la. Junto com reconcile/livekit_roster.go é o
// único código do projeto que conhece o SDK de servidor do LiveKit.
package lkroom

import (
	"context"
	"errors"
	"fmt"

	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/twitchtv/twirp"
)

// Client é o acesso às salas do LiveKit.
type Client struct {
	rs *lksdk.RoomServiceClient
}

// New devolve um Client. url pode ser ws(s):// ou http(s)://.
func New(url, apiKey, secret string) *Client {
	return &Client{rs: lksdk.NewRoomServiceClient(url, apiKey, secret)}
}

func notFound(err error) bool {
	var te twirp.Error
	return errors.As(err, &te) && te.Code() == twirp.NotFound
}

// Identities devolve as identidades de quem está em room. Uma sala que ainda
// não existe no LiveKit (ninguém entrou) devolve lista vazia e nil.
func (c *Client) Identities(ctx context.Context, room string) ([]string, error) {
	res, err := c.rs.ListParticipants(ctx, &livekit.ListParticipantsRequest{Room: room})
	if err != nil {
		if notFound(err) {
			return nil, nil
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

// Count devolve quantas pessoas estão em room agora.
func (c *Client) Count(ctx context.Context, room string) (int, error) {
	ids, err := c.Identities(ctx, room)
	return len(ids), err
}

// End encerra room: o LiveKit desconecta todos os participantes. Uma sala que
// não existe no LiveKit já está encerrada e não é erro.
func (c *Client) End(ctx context.Context, room string) error {
	if _, err := c.rs.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: room}); err != nil && !notFound(err) {
		return fmt.Errorf("encerrar sala: %w", err)
	}
	return nil
}

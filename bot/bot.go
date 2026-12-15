package bot

import (
	"context"
	"log"
	"sync"

	"github.com/disgoorg/disgo"
	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/cache"
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/disgo/gateway"
	"github.com/disgoorg/disgo/voice"
	"github.com/disgoorg/snowflake/v2"
	"github.com/thomas-vilte/dave-go/session"
)

type Bot struct {
	Client  *bot.Client
	queues  map[snowflake.ID]*Queue
	playing map[snowflake.ID]bool
	mu      sync.Mutex
}

func New(token string) (*Bot, error) {
	b := &Bot{
		queues:  make(map[snowflake.ID]*Queue),
		playing: make(map[snowflake.ID]bool),
	}

	client, err := disgo.New(
		token,
		bot.WithGatewayConfigOpts(
			gateway.WithIntents(gateway.IntentGuildVoiceStates),
		),
		bot.WithCacheConfigOpts(
			cache.WithCaches(cache.FlagVoiceStates),
		),
		bot.WithVoiceManagerConfigOpts(
			voice.WithDaveSessionCreateFunc(session.CreateFunc()),
		),
		bot.WithEventListeners(
			bot.NewListenerFunc(func(e *events.Ready) {
				log.Printf("Бот вошёл как %s", e.User.Username)
			}),
			bot.NewListenerFunc(func(e *events.ApplicationCommandInteractionCreate) {
				b.onApplicationCommand(e)
			}),
		),
	)
	if err != nil {
		return nil, err
	}

	b.Client = client
	return b, nil
}

func (b *Bot) Start() error {
	cmd := discord.SlashCommandCreate{
		Name:        "play",
		Description: "Воспроизвести трек или добавить в очередь",
		Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionString{
				Name:        "query",
				Description: "URL YouTube или название трека",
				Required:    true,
			},
		},
	}

	_, err := b.Client.Rest.SetGlobalCommands(
		b.Client.ApplicationID,
		[]discord.ApplicationCommandCreate{cmd},
	)

	return err
}

func (b *Bot) Stop() {
	if b.Client != nil {
		b.Client.Close(context.Background())
	}
}

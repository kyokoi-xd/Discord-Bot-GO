package bot

import (
	"context"
	"log"
	"sync"

	"discord-music-bot/audio"

	"github.com/disgoorg/snowflake/v2"
)

type Track struct {
	URL   string
	Title string
}

type Queue struct {
	mu    sync.Mutex
	items []Track
}

// Enqueue добавляет трек в конец очереди.
func (q *Queue) Enqueue(t Track) {
	q.mu.Lock()
	defer q.mu.Unlock()

	q.items = append(q.items, t)
}

// Dequeue извлекает первый трек из очереди.
func (q *Queue) Dequeue() (Track, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()

	if len(q.items) == 0 {
		return Track{}, false
	}

	t := q.items[0]
	q.items = q.items[1:]

	return t, true
}

// Len возвращает количество треков в очереди.
func (q *Queue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()

	return len(q.items)
}

// getQueue возвращает очередь сервера.
// Если очереди ещё нет, создаёт её.
func (b *Bot) getQueue(guildID snowflake.ID) *Queue {
	b.mu.Lock()
	defer b.mu.Unlock()

	if q, ok := b.queues[guildID]; ok {
		return q
	}

	q := &Queue{}
	b.queues[guildID] = q

	return q
}

// ensurePlaying запускает воспроизведение,
// если для сервера оно ещё не запущено.
func (b *Bot) ensurePlaying(
	guildID snowflake.ID,
	channelID snowflake.ID,
	q *Queue,
) {
	b.mu.Lock()

	if b.playing[guildID] {
		b.mu.Unlock()
		return
	}

	b.playing[guildID] = true
	b.mu.Unlock()

	go b.playLoop(guildID, channelID, q)
}

// playLoop воспроизводит треки из очереди.
func (b *Bot) playLoop(
	guildID snowflake.ID,
	channelID snowflake.ID,
	q *Queue,
) {
	defer func() {
		b.mu.Lock()
		b.playing[guildID] = false
		b.mu.Unlock()
	}()

	// Получаем голосовое соединение.
	conn := b.Client.VoiceManager.CreateConn(guildID)

	ctx := context.Background()

	// Подключаемся к голосовому каналу.
	if err := conn.Open(ctx, channelID, false, false); err != nil {
		log.Printf("Не удалось подключиться к каналу: %v", err)
		return
	}

	// Закрываем соединение после завершения воспроизведения.
	defer conn.Close()

	for {
		track, ok := q.Dequeue()
		if !ok {
			return
		}

		log.Printf("Воспроизведение: %s", track.Title)

		if err := audio.PlayTrackDisgo(conn, track.URL); err != nil {
			log.Printf("Ошибка воспроизведения: %v", err)
		}
	}
}

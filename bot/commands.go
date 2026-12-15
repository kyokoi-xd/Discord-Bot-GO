package bot

import (
	"fmt"
	"log"
	"os/exec"
	"strings"

	"encoding/json"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
)

type SearchResult struct {
	Title    string
	URL      string
	Duration string
}

// onApplicationCommand обрабатывает slash-команды.
func (b *Bot) onApplicationCommand(e *events.ApplicationCommandInteractionCreate) {
	data, ok := e.Data.(discord.SlashCommandInteractionData)
	if !ok || data.CommandName() != "play" {
		return
	}

	// Откладываем ответ, чтобы Discord не завершил interaction по тайм-ауту.
	if err := e.DeferCreateMessage(true); err != nil {
		log.Printf("Ошибка deferred-ответа: %v", err)
		return
	}

	query := data.String("query")

	// Команда доступна только на сервере.
	guildIDPtr := e.GuildID()
	if guildIDPtr == nil {
		b.followup(e, "❌ Команда доступна только на сервере.")
		return
	}

	guildID := *guildIDPtr
	userID := e.User().ID

	// Проверяем, находится ли пользователь в голосовом канале.
	vs, ok := b.Client.Caches.VoiceState(guildID, userID)
	if !ok || vs.ChannelID == 0 {
		b.followup(e, "❌ Вы должны находиться в голосовом канале.")
		return
	}

	q := b.getQueue(guildID)

	// Если передана ссылка, добавляем её в очередь.
	if strings.HasPrefix(query, "http://") || strings.HasPrefix(query, "https://") {
		q.Enqueue(Track{
			URL:   query,
			Title: query,
		})

		b.ensurePlaying(guildID, vs.ChannelID, q)
		b.followup(e, fmt.Sprintf("➕ Добавлено в очередь: %s", query))
		return
	}

	// Иначе ищем треки на YouTube.
	results, err := searchYouTube(query, 5)
	if err != nil {
		log.Printf("Ошибка поиска YouTube: %v", err)
		b.followup(e, "❌ Не удалось выполнить поиск.")
		return
	}

	if len(results) == 0 {
		b.followup(e, "❌ Ничего не найдено.")
		return
	}

	var sb strings.Builder
	sb.WriteString("🔍 Найденные треки:\n")

	for idx, result := range results {
		sb.WriteString(fmt.Sprintf(
			"%d. %s (%s)\n",
			idx+1,
			result.Title,
			result.Duration,
		))
	}

	sb.WriteString("\n⚠️ Выбор трека пока не реализован.")

	b.followup(e, sb.String())
}

// searchYouTube ищет видео через установленную утилиту yt-dlp.
func searchYouTube(query string, limit int) ([]SearchResult, error) {
	if strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("поисковый запрос пуст")
	}

	if limit <= 0 {
		return nil, fmt.Errorf("лимит результатов должен быть больше нуля")
	}

	cmd := exec.Command(
		"yt-dlp",
		"--dump-single-json",
		"--flat-playlist",
		"--no-warnings",
		fmt.Sprintf("ytsearch%d:%s", limit, query),
	)

	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ошибка поиска YouTube: %w", err)
	}

	var response struct {
		Entries []struct {
			ID         string  `json:"id"`
			Title      string  `json:"title"`
			Duration   float64 `json:"duration"`
			URL        string  `json:"url"`
			WebpageURL string  `json:"webpage_url"`
		} `json:"entries"`
	}

	if err := json.Unmarshal(output, &response); err != nil {
		return nil, fmt.Errorf("ошибка разбора результатов: %w", err)
	}

	results := make([]SearchResult, 0, len(response.Entries))

	for _, entry := range response.Entries {
		url := entry.WebpageURL

		if url == "" {
			url = entry.URL
		}

		if !strings.HasPrefix(url, "http://") &&
			!strings.HasPrefix(url, "https://") &&
			entry.ID != "" {
			url = "https://www.youtube.com/watch?v=" + entry.ID
		}

		duration := "неизвестно"

		if entry.Duration > 0 {
			seconds := int(entry.Duration)
			duration = fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
		}

		results = append(results, SearchResult{
			Title:    entry.Title,
			URL:      url,
			Duration: duration,
		})
	}

	return results, nil
}

// followup отправляет сообщение после deferred-ответа.
func (b *Bot) followup(e *events.ApplicationCommandInteractionCreate, content string) {
	_, err := b.Client.Rest.CreateFollowupMessage(
		e.ApplicationID(),
		e.Token(),
		discord.MessageCreate{
			Content: content,
		},
	)

	if err != nil {
		log.Printf("Ошибка followup-сообщения: %v", err)
	}
}

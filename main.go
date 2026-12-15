package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	musicbot "discord-music-bot/bot"

	"github.com/joho/godotenv"
)

func main() {
	// Загружаем переменные окружения из .env
	if err := godotenv.Load(); err != nil {
		log.Println("Файл .env не найден, используются переменные окружения")
	}

	// Получаем токен Discord
	token := strings.TrimSpace(os.Getenv("DISCORD_TOKEN"))
	if token == "" {
		log.Fatal("DISCORD_TOKEN не установлен. Создайте .env с токеном бота")
	}

	// Создаём музыкального бота
	b, err := musicbot.New(token)
	if err != nil {
		log.Fatal("Ошибка создания бота: ", err)
	}
	defer b.Stop()

	// Регистрируем slash-команды
	if err := b.Start(); err != nil {
		log.Fatal("Ошибка регистрации команд: ", err)
	}

	// Подключаемся к Discord Gateway
	if err := b.Client.OpenGateway(context.Background()); err != nil {
		log.Fatal("Ошибка подключения к Discord: ", err)
	}

	log.Println("Бот запущен")

	// Ожидаем завершения программы
	sc := make(chan os.Signal, 1)
	signal.Notify(sc, syscall.SIGINT, syscall.SIGTERM, os.Interrupt)
	<-sc

	log.Println("Завершение работы бота...")
}

package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/disgoorg/disgo/voice"
	"github.com/jj11hh/opus"
)

// executablePath возвращает абсолютный путь к программе
// относительно корневой папки проекта.
func executablePath(relativePath string) (string, error) {
	workingDir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("получение рабочей папки: %w", err)
	}

	path, err := filepath.Abs(filepath.Join(workingDir, relativePath))
	if err != nil {
		return "", fmt.Errorf("получение абсолютного пути: %w", err)
	}

	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("файл %s не найден: %w", path, err)
	}

	return path, nil
}

// PlayTrackDisgo воспроизводит аудио в голосовом канале Discord.
func PlayTrackDisgo(conn voice.Conn, url string) error {
	log.Println("[AUDIO] Подготавливаем аудиопоток")

	// Получаем путь к yt-dlp.
	ytDlpPath, err := executablePath(
		filepath.Join("yt-dlp", "yt-dlp.exe"),
	)
	if err != nil {
		return err
	}

	// Получаем путь к FFmpeg.
	ffmpegPath, err := executablePath(
		filepath.Join("ffmpeg", "bin", "ffmpeg.exe"),
	)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// yt-dlp загружает аудио и передаёт его в stdout.
	ytCmd := exec.CommandContext(
		ctx,
		ytDlpPath,
		"--no-playlist",
		"--no-warnings",
		"--no-progress",
		"--quiet",
		"-f", "bestaudio",
		"-o", "-",
		url,
	)

	ytStdout, err := ytCmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("создание stdout yt-dlp: %w", err)
	}

	var ytStderr bytes.Buffer
	ytCmd.Stderr = &ytStderr

	// FFmpeg получает аудиопоток через stdin.
	ffmpegCmd := exec.CommandContext(
		ctx,
		ffmpegPath,
		"-i", "pipe:0",
		"-f", "s16le",
		"-ar", "48000",
		"-ac", "2",
		"-loglevel", "error",
		"pipe:1",
	)

	ffmpegStdin, err := ffmpegCmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("создание stdin FFmpeg: %w", err)
	}

	stdout, err := ffmpegCmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("создание stdout FFmpeg: %w", err)
	}

	var ffmpegStderr bytes.Buffer
	ffmpegCmd.Stderr = &ffmpegStderr

	// Запускаем yt-dlp.
	log.Println("[AUDIO] Запускаем yt-dlp")

	if err := ytCmd.Start(); err != nil {
		return fmt.Errorf("запуск yt-dlp: %w", err)
	}

	ytStarted := true
	ytWaited := false

	ffmpegStarted := false
	ffmpegWaited := false

	// При досрочном завершении функции останавливаем процессы.
	defer func() {
		cancel()

		if ytStarted && !ytWaited {
			_ = ytCmd.Process.Kill()
			_ = ytCmd.Wait()
		}

		if ffmpegStarted && !ffmpegWaited {
			_ = ffmpegCmd.Process.Kill()
			_ = ffmpegCmd.Wait()
		}
	}()

	// Запускаем FFmpeg.
	log.Println("[AUDIO] Запускаем FFmpeg")

	if err := ffmpegCmd.Start(); err != nil {
		return fmt.Errorf("запуск FFmpeg: %w", err)
	}

	ffmpegStarted = true

	// Передаём данные из stdout yt-dlp в stdin FFmpeg.
	copyDone := make(chan error, 1)

	go func() {
		_, copyErr := io.Copy(ffmpegStdin, ytStdout)
		closeErr := ffmpegStdin.Close()

		if copyErr != nil {
			copyDone <- copyErr
			return
		}

		copyDone <- closeErr
	}()

	log.Println("[AUDIO] Поток передаётся в FFmpeg")
	log.Println("[AUDIO] FFmpeg запущен, читаем PCM")

	// Создаём Opus-кодировщик.
	encoder, err := opus.NewEncoder(48000, 2, opus.AppVoIP)
	if err != nil {
		return fmt.Errorf("создание Opus-кодировщика: %w", err)
	}

	// Ждём готовности DAVE перед отправкой аудио.
	deadline := time.After(15 * time.Second)
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for !conn.DAVE().Ready() {
		select {
		case <-deadline:
			return fmt.Errorf("DAVE-сессия не стала готова за 15 секунд")

		case <-ticker.C:

		case <-ctx.Done():
			return ctx.Err()
		}
	}

	log.Println("DAVE готова к отправке аудио")

	if err := conn.SetSpeaking(ctx, voice.SpeakingFlagMicrophone); err != nil {
		return fmt.Errorf("установка speaking-флага: %w", err)
	}

	defer conn.SetSpeaking(ctx, voice.SpeakingFlagNone)

	const (
		frameSamplesPerChannel = 960
		channels               = 2
		bytesPerSample         = 2
	)

	// Один PCM-фрейм: 20 мс, 48 кГц, 2 канала, 16 бит.
	pcmBytes := make([]byte,
		frameSamplesPerChannel*channels*bytesPerSample,
	)

	pcmInt16 := make([]int16, frameSamplesPerChannel*channels)
	opusBuf := make([]byte, 4000)

	// Читаем PCM и отправляем его в Discord.
	for {
		n, readErr := io.ReadFull(stdout, pcmBytes)

		if n > 0 {
			// Кодируем только полностью заполненный PCM-фрейм.
			if n == len(pcmBytes) {
				for i := 0; i < len(pcmInt16); i++ {
					pcmInt16[i] = int16(
						binary.LittleEndian.Uint16(
							pcmBytes[2*i : 2*i+2],
						),
					)
				}

				encodedBytes, encodeErr := encoder.Encode(
					pcmInt16,
					opusBuf,
				)
				if encodeErr != nil {
					return fmt.Errorf("кодирование Opus: %w", encodeErr)
				}

				if encodedBytes == 0 {
					return fmt.Errorf("Opus-кодировщик вернул пустой фрейм")
				}

				// Отправляем Opus-фрейм через Discord voice connection.
				written, writeErr := conn.UDP().Write(
					opusBuf[:encodedBytes],
				)
				if writeErr != nil {
					return fmt.Errorf("отправка Opus: %w", writeErr)
				}

				if written != encodedBytes {
					return fmt.Errorf(
						"отправлено %d байт из %d",
						written,
						encodedBytes,
					)
				}

				// Интервал между аудиофреймами — 20 мс.
				select {
				case <-time.After(20 * time.Millisecond):

				case <-ctx.Done():
					return ctx.Err()
				}
			}
		}

		if readErr != nil {
			if readErr == io.EOF || readErr == io.ErrUnexpectedEOF {
				break
			}

			return fmt.Errorf("чтение PCM: %w", readErr)
		}
	}

	// Ждём завершения передачи данных yt-dlp в FFmpeg.
	copyErr := <-copyDone

	// Дожидаемся завершения FFmpeg.
	ffmpegErr := ffmpegCmd.Wait()
	ffmpegWaited = true

	// Дожидаемся завершения yt-dlp.
	ytErr := ytCmd.Wait()
	ytWaited = true

	// Проверяем результат работы yt-dlp.
	if ytErr != nil {
		return fmt.Errorf(
			"ошибка yt-dlp: %w; stderr: %s",
			ytErr,
			strings.TrimSpace(ytStderr.String()),
		)
	}

	// Проверяем передачу данных между процессами.
	if copyErr != nil {
		return fmt.Errorf(
			"передача аудио в FFmpeg: %w",
			copyErr,
		)
	}

	// Проверяем результат работы FFmpeg.
	if ffmpegErr != nil {
		return fmt.Errorf(
			"ошибка FFmpeg: %w; stderr: %s",
			ffmpegErr,
			strings.TrimSpace(ffmpegStderr.String()),
		)
	}

	log.Println("[AUDIO] Воспроизведение завершено")

	return nil
}

package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"github.com/disgoorg/disgo/voice"
	"github.com/jj11hh/opus"
)

func PlayTrackDisgo(conn voice.Conn, url string) error {
	audioURL, err := getAudioURL(url)
	if err != nil {
		return fmt.Errorf("получение аудиоссылки через yt-dlp: %w", err)
	}

	ctx := context.Background()

	ffmpegCmd := exec.CommandContext(
		ctx,
		"ffmpeg",
		"-i", audioURL,
		"-f", "s16le",
		"-ar", "48000",
		"-ac", "2",
		"-loglevel", "error",
		"pipe:1",
	)

	stdout, err := ffmpegCmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("создание stdout ffmpeg: %w", err)
	}

	var stderr bytes.Buffer
	ffmpegCmd.Stderr = &stderr

	if err := ffmpegCmd.Start(); err != nil {
		return fmt.Errorf("запуск ffmpeg: %w", err)
	}

	encoder, err := opus.NewEncoder(48000, 2, opus.AppVoIP)
	if err != nil {
		_ = ffmpegCmd.Process.Kill()
		_ = ffmpegCmd.Wait()
		return fmt.Errorf("создание Opus-кодировщика: %w", err)
	}

	const (
		frameSamplesPerChannel = 960
		channels               = 2
		bytesPerSample         = 2
	)

	pcmBytes := make([]byte, frameSamplesPerChannel*channels*bytesPerSample)
	pcmInt16 := make([]int16, frameSamplesPerChannel*channels)
	opusBuf := make([]byte, 4000)

	for {
		n, readErr := io.ReadFull(stdout, pcmBytes)

		if n > 0 {
			samples := n / bytesPerSample

			for i := 0; i < samples; i++ {
				pcmInt16[i] = int16(
					binary.LittleEndian.Uint16(
						pcmBytes[2*i : 2*i+2],
					),
				)
			}

			// Кодируем только полный аудиокадр.
			if n == len(pcmBytes) {
				encodedBytes, encodeErr := encoder.Encode(
					pcmInt16,
					opusBuf,
				)
				if encodeErr != nil {
					_ = ffmpegCmd.Process.Kill()
					_ = ffmpegCmd.Wait()
					return fmt.Errorf("кодирование Opus: %w", encodeErr)
				}

				_ = encodedBytes
			}
		}

		if readErr != nil {
			if readErr == io.EOF || readErr == io.ErrUnexpectedEOF {
				break
			}

			_ = ffmpegCmd.Process.Kill()
			_ = ffmpegCmd.Wait()
			return fmt.Errorf("чтение PCM: %w", readErr)
		}
	}

	if err := ffmpegCmd.Wait(); err != nil {
		return fmt.Errorf(
			"ffmpeg завершился с ошибкой: %w; stderr: %s",
			err,
			strings.TrimSpace(stderr.String()),
		)
	}

	return fmt.Errorf(
		"аудиоданные получены и закодированы, но отправка Opus через корректный voice API ещё не реализована",
	)
}

func getAudioURL(pageURL string) (string, error) {
	cmd := exec.Command(
		"yt-dlp",
		"-f", "bestaudio",
		"-g",
		pageURL,
	)

	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("запуск yt-dlp: %w", err)
	}

	audioURL := strings.TrimSpace(string(output))
	if audioURL == "" {
		return "", fmt.Errorf("yt-dlp вернул пустую ссылку")
	}

	return audioURL, nil
}

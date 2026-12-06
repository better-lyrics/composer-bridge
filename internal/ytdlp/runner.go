package ytdlp

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"regexp"
	"time"
)

// VideoIDRe matches the canonical 11-character YouTube video ID.
var VideoIDRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{11}$`)

const (
	// playerSkip skips redundant Innertube round trips.
	playerSkip = "configs,initial_data"
	// playerSkipFallback keeps the configs request, which some yt-dlp
	// releases (2026.12.06) crash without.
	playerSkipFallback = "initial_data"

	stderrTailLimit = 500
	// killWaitDelay bounds the time we wait for orphaned child processes
	// (e.g. ffmpeg) holding inherited stdout/stderr pipes after the parent
	// is killed by context cancellation.
	killWaitDelay = 250 * time.Millisecond
)

func videoURL(videoID string) string {
	return "https://www.youtube.com/watch?v=" + videoID
}

func validateVideoID(videoID string) error {
	if !VideoIDRe.MatchString(videoID) {
		return fmt.Errorf("invalid videoID %q", videoID)
	}
	return nil
}

func stderrTail(buf *bytes.Buffer) string {
	b := buf.Bytes()
	if len(b) <= stderrTailLimit {
		return string(b)
	}
	return string(b[len(b)-stderrTailLimit:])
}

func wrapRunError(verb, videoID string, runErr error, stderr *bytes.Buffer) error {
	return fmt.Errorf("yt-dlp %s %s: %w (stderr: %s)", verb, videoID, runErr, stderrTail(stderr))
}

// unboundLocalRe matches Python's UnboundLocalError message, 3.11+ and older.
var unboundLocalRe = regexp.MustCompile(`cannot access local variable|local variable '\w+' referenced before assignment`)

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// run retries once without player_skip=configs when yt-dlp crashes with an
// UnboundLocalError before writing stdout. A nil stdout discards output.
func run(ctx context.Context, ytdlpPath, verb, videoID string, preferPremium bool, stdout io.Writer, buildArgs func(extractorArgs string) []string) error {
	var out *countingWriter
	if stdout != nil {
		out = &countingWriter{w: stdout}
	}
	stderr, err := runOnce(ctx, ytdlpPath, buildArgs(buildExtractorArgs(preferPremium, playerSkip)), out)
	if err != nil && (out == nil || out.n == 0) && unboundLocalRe.Match(stderr.Bytes()) {
		slog.Warn("yt-dlp crashed, retrying without player_skip=configs", "verb", verb, "video", videoID, "stderr", stderrTail(stderr))
		stderr, err = runOnce(ctx, ytdlpPath, buildArgs(buildExtractorArgs(preferPremium, playerSkipFallback)), out)
	}
	if err != nil {
		return wrapRunError(verb, videoID, err, stderr)
	}
	return nil
}

func runOnce(ctx context.Context, ytdlpPath string, args []string, stdout *countingWriter) (*bytes.Buffer, error) {
	cmd := exec.CommandContext(ctx, ytdlpPath, args...)
	cmd.WaitDelay = killWaitDelay
	cmd.Env = execEnv()
	var stderr bytes.Buffer
	if stdout != nil {
		cmd.Stdout = stdout
	}
	cmd.Stderr = &stderr
	return &stderr, cmd.Run()
}

// FetchInfo runs `yt-dlp -j` for the given videoID and parses the JSON output.
// Rejects malformed video IDs before forking. Honors ctx cancellation. An empty
// cookiesPath omits the --cookies flag. When preferPremium is true, the
// extractor-args chain tries YouTube Music's higher quality tier first.
func FetchInfo(ctx context.Context, ytdlpPath, videoID, cookiesPath string, preferPremium bool) (*Info, error) {
	if err := validateVideoID(videoID); err != nil {
		return nil, err
	}
	var stdout bytes.Buffer
	err := run(ctx, ytdlpPath, "info", videoID, preferPremium, &stdout, func(extractorArgs string) []string {
		args := []string{
			"-j",
			"--skip-download",
			"--no-playlist",
			"--extractor-args", extractorArgs,
		}
		if cookiesPath != "" {
			args = append(args, "--cookies", cookiesPath)
		}
		return append(args, videoURL(videoID))
	})
	if err != nil {
		return nil, err
	}
	info, err := Parse(stdout.Bytes())
	if err != nil {
		return nil, fmt.Errorf("yt-dlp info %s: %w", videoID, err)
	}
	return info, nil
}

// StreamAudio runs yt-dlp for the given videoID using the format selector chosen
// by FormatSelector(format) and copies its stdout into w. Rejects malformed video
// IDs before forking. Honors ctx cancellation. An empty format defaults to opus.
// An empty cookiesPath omits the --cookies flag. When preferPremium is true, the
// extractor-args chain tries YouTube Music's higher quality tier first.
func StreamAudio(ctx context.Context, ytdlpPath, videoID, format, cookiesPath string, preferPremium bool, w io.Writer) error {
	if err := validateVideoID(videoID); err != nil {
		return err
	}
	return run(ctx, ytdlpPath, "audio", videoID, preferPremium, w, func(extractorArgs string) []string {
		args := []string{
			"-f", FormatSelector(format),
			"-o", "-",
			"--quiet",
			"--no-playlist",
			"--extractor-args", extractorArgs,
		}
		if cookiesPath != "" {
			args = append(args, "--cookies", cookiesPath)
		}
		return append(args, videoURL(videoID))
	})
}

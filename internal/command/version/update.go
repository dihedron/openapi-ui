package version

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// maxAnswer bounds the answer: the one of a release with 39 assets, is 68 KB.
const maxAnswer = 1 << 20

// releaseURL and timeout are variables for the tests.
var (
	releaseURL = "https://api.github.com/repos/dihedron/openapi-ui/releases/latest"
	timeout    = 5 * time.Second
)

// latest asks GitHub for the version of the latest release. The answer is not
// trusted: it is read up to 1 MiB, only tag_name is used and it must be
// MAJOR.MINOR.PATCH, and no error carries any of its text, since errors are
// printed. No redirect is followed.
func latest(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseURL, nil)
	if err != nil {
		return "", fmt.Errorf("update check: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "openapi-ui")
	client := &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("update check: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("update check: GitHub answered %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return "", fmt.Errorf("update check: %w", err)
	}
	if len(body) > maxAnswer {
		return "", errors.New("update check: the answer is larger than 1 MiB")
	}
	var release struct {
		Tag string `json:"tag_name"`
	}
	if err := json.Unmarshal(body, &release); err != nil {
		return "", errors.New("update check: the answer is not understood")
	}
	v := strings.TrimPrefix(release.Tag, "v")
	if !triple.MatchString(v) {
		return "", errors.New("update check: the latest release has no version of the form MAJOR.MINOR.PATCH")
	}
	return v, nil
}

// triple is MAJOR.MINOR.PATCH, of numbers that fit in 32 bits.
var triple = regexp.MustCompile(`^[0-9]{1,9}\.[0-9]{1,9}\.[0-9]{1,9}$`)

// newer says whether the release v comes after the version current. It is
// false for a current version that is no release, such as that of a snapshot.
func newer(v, current string) bool {
	if !triple.MatchString(v) || !triple.MatchString(current) {
		return false
	}
	a, b := strings.Split(v, "."), strings.Split(current, ".")
	for i := range a {
		x, _ := strconv.Atoi(a[i]) // triple allows digits only
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}

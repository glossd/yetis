package common

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// CompareVersion compares two versions in the form vX.Y.Z.
// It returns -1 if a < b, 0 if a == b, and 1 if a > b.
func CompareVersion(a, b string) (int, error) {
	va, err := parse(a)
	if err != nil {
		return 0, err
	}
	vb, err := parse(b)
	if err != nil {
		return 0, err
	}

	for i := range va {
		switch {
		case va[i] < vb[i]:
			return -1, nil
		case va[i] > vb[i]:
			return 1, nil
		}
	}
	return 0, nil
}

// parse splits "vX.Y.Z" into its three numeric parts.
func parse(s string) ([3]uint64, error) {
	var v [3]uint64

	if !strings.HasPrefix(s, "v") {
		return v, fmt.Errorf("invalid version %q: missing 'v' prefix", s)
	}

	parts := strings.Split(s[1:], ".")
	if len(parts) != 3 {
		return v, fmt.Errorf("invalid version %q: expected vX.Y.Z", s)
	}

	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return v, fmt.Errorf("invalid version %q: %w", s, err)
		}
		v[i] = n
	}
	return v, nil
}

func FetchLatestVersion(ctx context.Context) (string, error) {
	tags, err := fetchTags(ctx, "glossd", "yetis")
	if err != nil {
		return "", err
	}
	return highestTag(tags), nil
}

// highestTag returns the tag with the greatest version number.
func highestTag(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	var best string
	for _, tag := range tags[1:] {
		if best == "" {
			_, err := parse(tag)
			if err == nil {
				best = tag
			} else {
				continue
			}
		}
		res, err := CompareVersion(tag, best)
		if err != nil {
			continue
		}
		if res > 0 {
			best = tag
		}
	}
	return best
}

// fetchTags returns the names of all tags in the repository.
func fetchTags(ctx context.Context, owner, repo string) ([]string, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/%s/git/matching-refs/tags", owner, repo)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "latest-tag")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub API returned %s", resp.Status)
	}

	var refs []struct {
		Ref string `json:"ref"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&refs); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	tags := make([]string, 0, len(refs))
	for _, r := range refs {
		tags = append(tags, strings.TrimPrefix(r.Ref, "refs/tags/"))
	}
	return tags, nil
}

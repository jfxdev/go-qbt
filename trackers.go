package qbt

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// AddTrackers adds one or more trackers to a torrent. Adding a tracker
// that's already present on the torrent is a no-op on qBittorrent's side.
func (qb *Client) AddTrackers(hash string, urls []string) error {
	return qb.postTrackerAction("addTrackers", "add trackers", url.Values{
		"hash": {hash},
		"urls": {strings.Join(urls, "\n")},
	})
}

// RemoveTrackers removes one or more trackers from a torrent. Removing a
// tracker that isn't present on the torrent is a no-op on qBittorrent's
// side.
func (qb *Client) RemoveTrackers(hash string, urls []string) error {
	list, err := qb.trackerList(urls)
	if err != nil {
		return fmt.Errorf("failed to remove trackers: %w", err)
	}

	return qb.postTrackerAction("removeTrackers", "remove trackers", url.Values{
		"hash": {hash},
		"urls": {list},
	})
}

// EditTracker swaps a torrent tracker's URL in place, preserving
// per-tracker state (like tier) that a RemoveTrackers+AddTrackers pair
// would lose.
func (qb *Client) EditTracker(hash, origURL, newURL string) error {
	// qBittorrent 5.2 reads the current URL from "url", older releases from
	// "origUrl". Each ignores the other, so sending both avoids a version check.
	return qb.postTrackerAction("editTracker", "edit tracker", url.Values{
		"hash":    {hash},
		"url":     {origURL},
		"origUrl": {origURL},
		"newUrl":  {newURL},
	})
}

// trackerList builds the "|" separated list removeTrackers expects. Since
// qBittorrent 5.1 each entry is percent-decoded, so "%" and "|" inside a URL
// have to be escaped there. Older releases take the entries literally and
// cannot receive a URL containing "|".
func (qb *Client) trackerList(urls []string) (string, error) {
	if !strings.ContainsAny(strings.Join(urls, ""), "%|") {
		return strings.Join(urls, "|"), nil
	}

	version, err := qb.GetAPIVersion()
	if err != nil {
		return "", err
	}
	decodes := decodesTrackerURLs(version)

	escaper := strings.NewReplacer("%", "%25", "|", "%7C")
	entries := make([]string, len(urls))
	for i, trackerURL := range urls {
		switch {
		case decodes:
			entries[i] = escaper.Replace(trackerURL)
		case strings.Contains(trackerURL, "|"):
			return "", fmt.Errorf("WebAPI %s cannot remove a tracker URL containing %q", version, "|")
		default:
			entries[i] = trackerURL
		}
	}

	return strings.Join(entries, "|"), nil
}

// decodesTrackerURLs reports whether the WebAPI version is newer than 2.11.2,
// the last one of qBittorrent 5.0.
func decodesTrackerURLs(version string) bool {
	var parts [3]int
	for i, part := range strings.SplitN(strings.TrimSpace(version), ".", len(parts)) {
		parts[i], _ = strconv.Atoi(part)
	}
	major, minor, patch := parts[0], parts[1], parts[2]

	return major > 2 || (major == 2 && (minor > 11 || (minor == 11 && patch > 2)))
}

func (qb *Client) postTrackerAction(action, description string, data url.Values) error {
	headers := map[string]string{
		"Content-Type": "application/x-www-form-urlencoded",
	}

	endpoint := fmt.Sprintf("%s/api/v2/torrents/%s", qb.config.BaseURL, action)

	resp, err := qb.doWithRetry(http.MethodPost, endpoint, []byte(data.Encode()), headers)
	if err != nil {
		return fmt.Errorf("failed to %s: %w", description, err)
	}
	defer resp.Body.Close()

	// qBittorrent 5.2 answers 204 to actions that return nothing.
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("failed to %s. Status: %d, Response: %s", description, resp.StatusCode, body)
	}

	return nil
}

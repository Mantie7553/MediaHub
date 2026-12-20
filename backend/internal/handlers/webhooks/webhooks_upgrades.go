package webhooks

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

const (
	// a season pack sends one Download per file, a few seconds apart: its upgrades are told
	// once none has come for this long
	upgradeQuiet = 2 * time.Minute
	// and at the latest this long after the first, so a slow trickle is still told
	upgradeMaxWait = 15 * time.Minute
)

// the series or movie an upgrade is for
type upgradeKey struct {
	table string
	arrID int
}

// upgrades gathered for one series or movie, waiting to be told
type pendingUpgrade struct {
	u     upgrade
	first time.Time
	timer *time.Timer
	// whether the gathered files came in different qualities
	mixed bool
}

/*
upgradeBatcher gathers a series' upgrades so a season pack is one notification naming all its
episodes, not one per file. Upgrades still waiting when the server stops are not told
*/
type upgradeBatcher struct {
	quiet, maxWait time.Duration
	send           func(upgrade)

	mu      sync.Mutex
	pending map[upgradeKey]*pendingUpgrade
}

func newUpgradeBatcher(quiet, maxWait time.Duration, send func(upgrade)) *upgradeBatcher {
	return &upgradeBatcher{quiet: quiet, maxWait: maxWait, send: send, pending: map[upgradeKey]*pendingUpgrade{}}
}

/*
Function:	add
Purpose:	gather an upgrade with the others of its series or movie, told once none has come
for the quiet time, or the longest wait has passed
Params:
  - u: the upgrade
*/
func (b *upgradeBatcher) add(u upgrade) {
	key := upgradeKey{u.table, u.arrID}
	b.mu.Lock()
	defer b.mu.Unlock()
	p, ok := b.pending[key]
	if !ok {
		p = &pendingUpgrade{u: u, first: time.Now()}
		p.u.episodes = append([]episodeNumber(nil), u.episodes...)
		p.timer = time.AfterFunc(b.quiet, func() { b.flush(key) })
		b.pending[key] = p
		return
	}
	p.u.episodes = append(p.u.episodes, u.episodes...)
	if u.quality != p.u.quality {
		p.mixed = true
	}
	wait := min(b.quiet, time.Until(p.first.Add(b.maxWait)))
	p.timer.Reset(max(wait, 0))
}

// tell a series' or movie's gathered upgrades
func (b *upgradeBatcher) flush(key upgradeKey) {
	b.mu.Lock()
	p, ok := b.pending[key]
	delete(b.pending, key)
	b.mu.Unlock()
	if !ok {
		return
	}
	if p.mixed {
		p.u.quality = ""
	}
	b.send(p.u)
}

// the episodes an event is about
func episodeNumbers(episodes []sonarrEpisode) []episodeNumber {
	out := make([]episodeNumber, 0, len(episodes))
	for _, e := range episodes {
		out = append(out, episodeNumber{e.SeasonNumber, e.EpisodeNumber})
	}
	return out
}

/*
Function:	upgradedSummary
Purpose:	which episodes were upgraded: "S01E05", a run of one season "S01E01-E12", the
count in one season "8 episodes of season 1", or the count; "" for none (a movie)
*/
func upgradedSummary(episodes []episodeNumber) string {
	seen := map[episodeNumber]bool{}
	var eps []episodeNumber
	for _, e := range episodes {
		if !seen[e] {
			seen[e] = true
			eps = append(eps, e)
		}
	}
	sort.Slice(eps, func(i, j int) bool {
		if eps[i].season != eps[j].season {
			return eps[i].season < eps[j].season
		}
		return eps[i].episode < eps[j].episode
	})
	switch len(eps) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("S%02dE%02d", eps[0].season, eps[0].episode)
	}
	first, last := eps[0], eps[len(eps)-1]
	if first.season != last.season {
		return fmt.Sprintf("%d episodes", len(eps))
	}
	if last.episode-first.episode == len(eps)-1 {
		return fmt.Sprintf("S%02dE%02d-E%02d", first.season, first.episode, last.episode)
	}
	return fmt.Sprintf("%d episodes of season %d", len(eps), first.season)
}

package insights

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

/*
 * Changing a memory, rather than only reading one.
 *
 * The Manager has shown a project's memories for a while and could do nothing
 * about them. A wrong one stays wrong, keeps being retrieved, and keeps
 * steering the agent; the only remedy was to find the file by hand.
 *
 * Three facts about jcode's store shaped everything here, each established by
 * experiment against the real CLI rather than by reading its source:
 *
 *  1. Editing `content` in place works. jcode lists and keyword-searches the
 *     new text even when `search_text` and the embedding still describe the
 *     old.
 *  2. Clearing the embedding is tolerated. `list`, `search` and `stats` all
 *     keep working, and jcode can recompute it.
 *  3. `active: false` does NOT hide a memory from jcode. `memory list` and
 *     `memory search` both still return it.
 *
 * (3) is the important one and it decides the design: a soft delete would
 * remove the memory from this UI while the agent went on using it, which is
 * worse than not offering delete at all. So deleting means removing the key.
 */

// ErrMemoryNotFound means no project store on this machine holds that id.
var ErrMemoryNotFound = errors.New("memory not found")

/*
 * A memory file, kept as raw JSON.
 *
 * Decoded into a map rather than a struct so that fields this code has never
 * heard of survive the round trip. The store carries per-memory embeddings,
 * clusters, edges and reinforcement history, and a struct would silently drop
 * every one of them the first time the Manager saved a file.
 */
type memoryDoc struct {
	path string
	root map[string]json.RawMessage
	// mems is the decoded "memories" map: id to that memory's own raw object.
	mems map[string]map[string]json.RawMessage
}

func readMemoryDoc(path string) (*memoryDoc, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	doc := &memoryDoc{path: path, root: map[string]json.RawMessage{}}
	if err := json.Unmarshal(data, &doc.root); err != nil {
		return nil, err
	}
	doc.mems = map[string]map[string]json.RawMessage{}
	if raw, ok := doc.root["memories"]; ok {
		if err := json.Unmarshal(raw, &doc.mems); err != nil {
			return nil, err
		}
	}
	return doc, nil
}

/*
 * save writes the document back, atomically.
 *
 * Through a temporary file in the same directory and a rename, because this is
 * the user's own memory store and a half-written file is not a recoverable
 * state: jcode would fail to parse it and every memory for that project would
 * vanish at once. Rename within a directory is atomic on the platforms this
 * runs on, so a crash leaves either the old file or the new one.
 */
func (d *memoryDoc) save() error {
	encoded, err := json.Marshal(d.mems)
	if err != nil {
		return err
	}
	d.root["memories"] = encoded

	data, err := json.Marshal(d.root)
	if err != nil {
		return err
	}

	temp, err := os.CreateTemp(filepath.Dir(d.path), ".memory-*.json")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)

	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	// Flushed before the rename, so a crash cannot leave a file that exists,
	// parses as empty, and replaces one that did not.
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempName, d.path)
}

/*
 * findMemory locates the file holding an id, across every project store.
 *
 * Not derived from the working directory. The ids the UI shows come from
 * MemoriesWithHints, which deliberately scans every project file because a
 * session's recorded cwd is not always the project it belongs to. Resolving a
 * write by hashing the directory would therefore fail on exactly the memories
 * that were hardest to find in the first place.
 */
func (r Root) findMemory(id string) (*memoryDoc, error) {
	if r.Dir == "" || strings.TrimSpace(id) == "" {
		return nil, ErrMemoryNotFound
	}
	candidates, _ := filepath.Glob(filepath.Join(r.Dir, "memory", "projects", "*.json"))
	// The global store is a real place a memory can live, and one the UI shows
	// alongside the rest.
	candidates = append(candidates, filepath.Join(r.Dir, "memory", "global.json"))

	for _, path := range candidates {
		doc, err := readMemoryDoc(path)
		if err != nil {
			// A store this code cannot parse is not a reason to fail the whole
			// lookup: the id may well be in the next file.
			continue
		}
		if _, ok := doc.mems[id]; ok {
			return doc, nil
		}
	}
	return nil, ErrMemoryNotFound
}

/*
 * UpdateMemory rewrites one memory's content.
 *
 * The embedding is cleared rather than left alone. A stale vector means
 * semantic search keeps matching the text that used to be there, so an edited
 * memory would go on being retrieved for the meaning the user just removed --
 * the exact failure they were editing to fix. Clearing it costs a recompute
 * and is known to be safe (see the note at the top of this file).
 *
 * `search_text` is refreshed for the same reason, and `updated_at` is set
 * because something did change.
 */
func (r Root) UpdateMemory(id, content string) (*Memory, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, fmt.Errorf("a memory cannot be empty")
	}

	doc, err := r.findMemory(id)
	if err != nil {
		return nil, err
	}

	entry := doc.mems[id]
	set := func(key string, value any) error {
		encoded, err := json.Marshal(value)
		if err != nil {
			return err
		}
		entry[key] = encoded
		return nil
	}

	if err := set("content", content); err != nil {
		return nil, err
	}
	if err := set("search_text", searchText(content)); err != nil {
		return nil, err
	}
	// Empty, not absent: the field keeps its type so anything reading the file
	// without this code's knowledge still sees a list.
	if err := set("embedding", []float64{}); err != nil {
		return nil, err
	}
	if err := set("updated_at", time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return nil, err
	}

	doc.mems[id] = entry
	if err := doc.save(); err != nil {
		return nil, err
	}

	updated := &Memory{ID: id, Content: content}
	if raw, ok := entry["category"]; ok {
		_ = json.Unmarshal(raw, &updated.Category)
	}
	return updated, nil
}

/*
 * DeleteMemory removes a memory outright.
 *
 * A hard delete, and it has to be. Marking `active: false` looks like the
 * gentler option and is what an earlier design assumed, but jcode's own CLI
 * ignores that flag: `memory list` and `memory search` still return an
 * inactive memory. A soft delete would hide it here while the agent carried on
 * being steered by it, which is the worst of both.
 */
func (r Root) DeleteMemory(id string) error {
	doc, err := r.findMemory(id)
	if err != nil {
		return err
	}
	delete(doc.mems, id)
	return doc.save()
}

/*
 * searchText mirrors how jcode normalises content for keyword search.
 *
 * Lowercased, with punctuation flattened to spaces: the store's own entries
 * read "the clear indemnity bulk cancel target report" for content that says
 * "The CLEAR/INDEMNITY bulk-cancel target report". This does not have to match
 * byte for byte -- jcode rebuilds it -- but leaving the old text in place
 * would keep matching the words that were removed.
 */
func searchText(content string) string {
	var b strings.Builder
	b.Grow(len(content))
	lastSpace := false
	for _, r := range strings.ToLower(content) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastSpace = false
		default:
			if !lastSpace {
				b.WriteRune(' ')
				lastSpace = true
			}
		}
	}
	return strings.TrimSpace(b.String())
}

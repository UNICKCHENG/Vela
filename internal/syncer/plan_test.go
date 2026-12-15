package syncer

import "testing"

// A cloud file whose stored hash changed type since the baseline, as when
// Drive stores SHA-256 for a new version, has no hash to compare. Size and
// modification time decide, and a missing time never matches.
func TestHashTypeChangeIsAChange(t *testing.T) {
	local := Tree{"a.txt": {Size: 5, ModTime: "2026-01-01T00:00:00Z"}}
	base := &Snapshot{Local: local, Remote: Tree{"a.txt": {Size: 5, Hashes: map[string]string{"md5": "aaaa"}}}}
	for _, now := range []File{
		{Size: 5, Hashes: map[string]string{"sha256": "bbbb"}},
		{Size: 5, ModTime: "2026-01-02T00:00:00Z"},
	} {
		p, err := compare(Spec{Direction: "both"}, base, Snapshot{Local: local, Remote: Tree{"a.txt": now}}, "conflict", nil)
		if err != nil || len(p.Changes) != 1 || p.Changes[0].Action != "down" {
			t.Fatal(now, p.Changes, err)
		}
	}
	p, err := compare(Spec{Direction: "both"}, base, Snapshot{Local: local, Remote: base.Remote}, "conflict", nil)
	if err != nil || len(p.Changes) != 0 {
		t.Fatal("unchanged file planned", p.Changes, err)
	}
}

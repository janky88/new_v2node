package tsubasa

import "testing"

func TestBatchLimitsPreserveCounters(t *testing.T) {
	var input []Traffic
	for i := 1; i <= 75; i++ {
		input = append(input, Traffic{UID: i, Upload: maxBatchBytes + 3, Download: 5})
	}
	b, e := splitBatches(input)
	if e != nil {
		t.Fatal(e)
	}
	sums := map[int]Traffic{}
	ids := map[string]bool{}
	for _, p := range b {
		if len(p.Traffic) > Capacity || len(p.ID) != 32 || ids[p.ID] {
			t.Fatal("bad batch envelope")
		}
		ids[p.ID] = true
		seen := map[int]bool{}
		for _, u := range p.Traffic {
			if u.Upload > maxBatchBytes || u.Download > maxBatchBytes || seen[u.UID] {
				t.Fatal("bad batch item")
			}
			seen[u.UID] = true
			x := sums[u.UID]
			x.UID = u.UID
			x.Upload += u.Upload
			x.Download += u.Download
			sums[u.UID] = x
		}
	}
	for _, u := range input {
		if sums[u.UID] != u {
			t.Fatal("counter lost")
		}
	}
}

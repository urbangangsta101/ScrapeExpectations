package sources

import "testing"

func TestNearHit(t *testing.T) {
	hits := []Hit{{ID: "1", Name: "Casino Royale", Year: 2000}, {ID: "2", Name: "Quantum of Solace", Year: 2003}, {ID: "3", Name: "Royal Battle"}}
	if b := BestHit(hits, "casinoroyal", 0); b != 0 {
		t.Errorf("casinoroyal: %d", b)
	}
	if b := BestHit(hits, "casino royal", 2000); b != 0 {
		t.Errorf("casino royal 2000: %d", b)
	}
	if b := BestHit(hits, "casino royal", 1985); b != -1 {
		t.Errorf("wrong year should ask: %d", b)
	}
	if b := BestHit([]Hit{{Name: "Godfather"}, {Name: "Godfathr"}}, "godfathe", 0); b != -1 {
		t.Errorf("two near misses should ask: %d", b)
	}
	if b := BestHit([]Hit{{Name: "Cars"}, {Name: "Carrie"}}, "cats", 0); b != -1 {
		t.Errorf("short titles must match exactly: %d", b)
	}
	if EditDistance("godfathr", "godfather") != 1 || EditDistance("recieve", "receive") != 1 {
		t.Error("distance")
	}
}

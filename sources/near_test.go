package sources

import "testing"

func TestNearHit(t *testing.T) {
	hits := []Hit{{ID: "1", Name: "Battle Royale", Year: 2000}, {ID: "2", Name: "Battle Royale II: Requiem", Year: 2003}, {ID: "3", Name: "Royal Battle"}}
	if b := BestHit(hits, "battleroyal", 0); b != 0 {
		t.Errorf("battleroyal: %d", b)
	}
	if b := BestHit(hits, "battle royal", 2000); b != 0 {
		t.Errorf("battle royal 2000: %d", b)
	}
	if b := BestHit(hits, "battle royal", 1985); b != -1 {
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

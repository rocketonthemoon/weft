package agent

import "testing"

func TestATalkThatIsSummedUp(t *testing.T) {
	b := newBench(t, nil)
	b.start()
	b.ask("used 1000 100 0\ncompact What we said\ncompact fails\nsay On it goes")
	var did []string
	_, list := b.until(Idle)
	for _, e := range list {
		if e.Compact != nil {
			did = append(did, e.Compact.Is+" "+e.Text+" "+e.Compact.Error)
			if e.Compact.From != 1100 || e.Ended == 0 {
				t.Errorf("%+v, %d", *e.Compact, e.Ended)
			}
		}
	}
	if len(did) != 2 || did[0] != "done What we said " || did[1] != "failed  no room for it" {
		t.Errorf("%q", did)
	}
}

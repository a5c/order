package coverage

import "testing"

func TestGradeCopies(t *testing.T) {
	cases := []struct {
		name               string
		kinds              []string
		code               string
		copies, media, off int
	}{
		{"original only", nil, "unprotected", 1, 1, 0},
		{"one onsite backup", []string{KindBackup}, "at-risk", 2, 2, 0},
		{"backup plus cloud", []string{KindBackup, KindCloud}, "3-2-1", 3, 3, 1},
		{"two clouds still 3-2-1", []string{KindCloud, KindCloud}, "3-2-1", 3, 2, 2},
		{"only cloud is partial", []string{KindCloud}, "partial", 2, 2, 1},
		{"cold drive is offsite", []string{KindColdDrive}, "partial", 2, 2, 1},
		{"archive is offsite", []string{KindArchive}, "partial", 2, 2, 1},
		{"three onsite backups miss offsite", []string{KindBackup, KindBackup, KindBackup}, "partial", 4, 2, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := GradeCopies(tc.kinds)
			if g.Code != tc.code || g.Copies != tc.copies || g.Media != tc.media || g.Offsite != tc.off {
				t.Fatalf("got %+v", g)
			}
			if g.Summary == "" || g.Label == "" {
				t.Fatalf("missing text: %+v", g)
			}
		})
	}
}

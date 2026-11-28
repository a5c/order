// Package coverage grades a dataset against the 3-2-1 rule.
// The live dataset counts as one copy on one medium. Recorded copies add to
// the count. backup is treated as another medium that stays onsite. cloud,
// cold-drive, and archive each count as an offsite or offline copy.
package coverage

// Grade is the 3-2-1 assessment for one dataset.
type Grade struct {
	Code         string `json:"code"`
	Label        string `json:"label"`
	Copies       int    `json:"copies"`
	Media        int    `json:"media"`
	Offsite      int    `json:"offsite"`
	MeetsCopies  bool   `json:"meets_copies"`
	MeetsMedia   bool   `json:"meets_media"`
	MeetsOffsite bool   `json:"meets_offsite"`
	Summary      string `json:"summary"`
}

// Copy kinds recorded by the catalog.
const (
	KindBackup    = "backup"
	KindCloud     = "cloud"
	KindColdDrive = "cold-drive"
	KindArchive   = "archive"
)

// GradeCopies scores the live original plus the given copy kinds.
func GradeCopies(kinds []string) Grade {
	media := map[string]struct{}{"live": {}}
	copies := 1
	offsite := 0
	for _, k := range kinds {
		copies++
		if k != "" {
			media[k] = struct{}{}
		}
		switch k {
		case KindCloud, KindColdDrive, KindArchive:
			offsite++
		}
	}
	g := Grade{
		Copies:       copies,
		Media:        len(media),
		Offsite:      offsite,
		MeetsCopies:  copies >= 3,
		MeetsMedia:   len(media) >= 2,
		MeetsOffsite: offsite >= 1,
	}
	met := 0
	if g.MeetsCopies {
		met++
	}
	if g.MeetsMedia {
		met++
	}
	if g.MeetsOffsite {
		met++
	}
	switch met {
	case 3:
		g.Code, g.Label = "3-2-1", "3-2-1"
	case 2:
		g.Code, g.Label = "partial", "Partial"
	case 1:
		g.Code, g.Label = "at-risk", "At risk"
	default:
		g.Code, g.Label = "unprotected", "Unprotected"
	}
	g.Summary = summary(g)
	return g
}

func summary(g Grade) string {
	copyWord := "copies"
	if g.Copies == 1 {
		copyWord = "copy"
	}
	mediaWord := "media"
	if g.Media == 1 {
		mediaWord = "medium"
	}
	off := "no offsite copy"
	if g.Offsite == 1 {
		off = "1 offsite copy"
	} else if g.Offsite > 1 {
		off = itoa(g.Offsite) + " offsite copies"
	}
	return itoa(g.Copies) + " " + copyWord + ", " + itoa(g.Media) + " " + mediaWord + ", " + off
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [16]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

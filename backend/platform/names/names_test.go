package names

import "testing"

func TestNormal(t *testing.T) {
	for in, want := range map[string]string{
		"  Almaz   TESFAYE ": "almaz tesfaye", "Zoë D'Angelo-Núñez": "zoe dangelo nunez", "አልማዝ ተስፋዬ": "አልማዝ ተስፋዬ",
		"Selam Flour Mill, P.L.C.": "selam flour mill p l c", "": "", "İbrahim": "ibrahim",
	} {
		if got := Normal(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	if Latin("አልማዝ") || !Latin("አልማዝ almaz") {
		t.Error("Latin letters")
	}
}

func TestAlike(t *testing.T) {
	for _, c := range []struct {
		a, b        string
		least, most int
	}{
		{"Almaz Tesfaye", "almaz tesfaye", 100, 100},
		{"Almaz Tesfaye", "Tesfaye Almaz", 100, 100},
		{"Almaz Tesfaye", "Almaz Tesfay", 90, 99},
		{"Mohammed Ahmed", "Muhamed Ahmad", 85, 99},
		{"Yusuf Hassan", "Youssouf Hasan", 88, 100},
		{"Osama bin Laden", "Usama Muhammed Awad bin Ladin", 80, 95},
		{"Almaz Tesfaye", "Almaz Girma", 0, 60},
		{"Bekele Worku", "Tolosa Bekana", 0, 60},
		{"Almaz", "Almaz Tesfaye Alemu", 0, 75},
		{"Gebre Trading PLC", "Gebre Trading Share Company", 100, 100},
		{"Selam Flour Mill", "Selam Coffee Union", 0, 75},
		{"", "Almaz", 0, 0},
	} {
		got := Alike(Normal(c.a), Normal(c.b))
		if got < c.least || got > c.most {
			t.Errorf("%s and %s: %d, not %d to %d", c.a, c.b, got, c.least, c.most)
		}
		if c.least > 80 && Sound(Normal(c.a)) == "" {
			t.Errorf("%s has no sound", c.a)
		}
		if back := Alike(Normal(c.b), Normal(c.a)); back-got > 3 || got-back > 3 {
			t.Errorf("%s and %s: %d one way, %d the other", c.a, c.b, got, back)
		}
	}
}

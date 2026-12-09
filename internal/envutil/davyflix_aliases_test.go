package envutil

import (
	"os"
	"testing"
)

func TestAlignBrandEnvPrefersDavyFlixThenVio(t *testing.T) {
	t.Setenv("DAVYFLIX_ALIGN_A", "new")
	t.Setenv("VIO_ALIGN_A", "old")
	t.Setenv("SILO_ALIGN_A", "older")
	t.Setenv("VIO_ALIGN_B", "vio")
	t.Setenv("SILO_ALIGN_B", "silo")
	t.Setenv("SILO_ALIGN_C", "only-silo")
	t.Setenv("DAVYFLIX_ALIGN_D", " ")
	t.Setenv("VIO_ALIGN_D", "vio-d")
	for _, name := range []string{"SILO_ALIGN_B", "DAVYFLIX_ALIGN_B", "DAVYFLIX_ALIGN_C", "VIO_ALIGN_C", "SILO_ALIGN_D"} {
		if _, ok := os.LookupEnv(name); !ok {
			t.Setenv(name, "") // registers cleanup for names AlignBrandEnv creates
		}
	}

	overrides := AlignBrandEnv()

	want := map[string]string{
		"DAVYFLIX_ALIGN_A": "new", "VIO_ALIGN_A": "new", "SILO_ALIGN_A": "new",
		"DAVYFLIX_ALIGN_B": "vio", "VIO_ALIGN_B": "vio", "SILO_ALIGN_B": "vio",
		"DAVYFLIX_ALIGN_C": "only-silo", "VIO_ALIGN_C": "only-silo", "SILO_ALIGN_C": "only-silo",
		"DAVYFLIX_ALIGN_D": "vio-d", "VIO_ALIGN_D": "vio-d", "SILO_ALIGN_D": "vio-d",
	}
	for name, value := range want {
		if got := os.Getenv(name); got != value {
			t.Errorf("%s = %q, want %q", name, got, value)
		}
	}
	lost := map[string]bool{}
	for _, o := range overrides {
		lost[o.Loser] = true
	}
	for _, name := range []string{"VIO_ALIGN_A", "SILO_ALIGN_A", "SILO_ALIGN_B"} {
		if !lost[name] {
			t.Errorf("override of %s not reported: %+v", name, overrides)
		}
	}
}

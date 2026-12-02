package scanner

import (
	"reflect"
	"testing"
)

func TestSplitVirtualRoots(t *testing.T) {
	t.Parallel()

	got, virtual := splitVirtualRoots([]string{"virtual://series", "/media/tv", "virtual:/movies"})
	if !virtual || !reflect.DeepEqual(got, []string{"/media/tv"}) {
		t.Fatalf("splitVirtualRoots = %q, %v; want [/media/tv], true", got, virtual)
	}
	got, virtual = splitVirtualRoots([]string{"/media/movies"})
	if virtual || !reflect.DeepEqual(got, []string{"/media/movies"}) {
		t.Fatalf("splitVirtualRoots = %q, %v; want [/media/movies], false", got, virtual)
	}
}

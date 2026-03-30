package fs_test

import (
	"testing"

	"github.com/mnehpets/fs"
)

// sampleTree builds:
//
//	.
//	├── a
//	│   ├── x.txt  -> "ax"
//	│   └── y.txt  -> "ay"
//	├── b
//	│   └── sub
//	│       └── z.txt  -> "bsubz"
//	└── c.txt      -> "c"
func sampleTree(t *testing.T) *fs.Tree[string] {
	t.Helper()
	tree := fs.NewTree[string]()
	for _, add := range []struct{ path, val string }{
		{"a/x.txt", "ax"},
		{"a/y.txt", "ay"},
		{"b/sub/z.txt", "bsubz"},
		{"c.txt", "c"},
	} {
		if err := tree.Add(add.path, add.val); err != nil {
			t.Fatalf("Add(%q): %v", add.path, err)
		}
	}
	return tree
}

func TestTree_Add_Get(t *testing.T) {
	tree := fs.NewTree[string]()

	// missing path
	if _, _, ok := tree.Get("x.txt"); ok {
		t.Error("Get missing: expected ok=false")
	}

	// root is always an interior node
	if _, isLeaf, ok := tree.Get("."); !ok || isLeaf {
		t.Errorf("Get root: want (_, false, true), got (_, %v, %v)", isLeaf, ok)
	}

	must(t, tree.Add("a/b.txt", "hello"))

	// leaf node
	v, isLeaf, ok := tree.Get("a/b.txt")
	if !ok || !isLeaf || v != "hello" {
		t.Errorf("Get leaf: want (hello, true, true), got (%q, %v, %v)", v, isLeaf, ok)
	}

	// synthesised directory
	_, isLeaf, ok = tree.Get("a")
	if !ok || isLeaf {
		t.Errorf("Get dir: want (_, false, true), got (_, %v, %v)", isLeaf, ok)
	}
}

func TestTree_Add_InvalidPath(t *testing.T) {
	tree := fs.NewTree[string]()
	for _, p := range []string{
		".",
		"",
		"/abs",
		"..",
		"../escape",
		"./a",
		"a/.",
		"a/..",
		"a/./b",
		"a/../b",
	} {
		if err := tree.Add(p, "x"); err == nil {
			t.Errorf("Add(%q): expected error", p)
		}
	}
}

func TestTree_Add_Duplicate(t *testing.T) {
	tree := fs.NewTree[string]()
	must(t, tree.Add("f.txt", "a"))
	if err := tree.Add("f.txt", "b"); err == nil {
		t.Error("Add duplicate: expected error")
	}
}

func TestTree_Add_ThroughLeaf(t *testing.T) {
	tree := fs.NewTree[string]()
	must(t, tree.Add("a", "leaf"))
	if err := tree.Add("a/b.txt", "x"); err == nil {
		t.Error("Add through leaf: expected error")
	}
}

func TestTree_Children_Sorted(t *testing.T) {
	tree := sampleTree(t)

	entries, ok := tree.Children(".")
	if !ok {
		t.Fatal("Children(.): expected ok=true")
	}
	wantNames := []string{"a", "b", "c.txt"}
	if len(entries) != len(wantNames) {
		t.Fatalf("Children(.): got %d entries, want %d", len(entries), len(wantNames))
	}
	for i, e := range entries {
		if e.Name != wantNames[i] {
			t.Errorf("entry[%d].Name = %q, want %q", i, e.Name, wantNames[i])
		}
	}

	// "a" has two sorted leaf children
	entries, ok = tree.Children("a")
	if !ok {
		t.Fatal("Children(a): expected ok=true")
	}
	if len(entries) != 2 || entries[0].Name != "x.txt" || entries[1].Name != "y.txt" {
		t.Errorf("Children(a): got %v", entries)
	}
	for _, e := range entries {
		if !e.IsLeaf {
			t.Errorf("Children(a): %q should be a leaf", e.Name)
		}
	}

	// interior node reported correctly
	rootEntries, _ := tree.Children(".")
	for _, e := range rootEntries {
		if e.Name == "a" && e.IsLeaf {
			t.Error("Children(.): 'a' should not be a leaf")
		}
	}
}

func TestTree_Children_OnLeaf(t *testing.T) {
	tree := sampleTree(t)
	if entries, ok := tree.Children("c.txt"); ok || entries != nil {
		t.Errorf("Children(leaf): expected (nil, false), got (%v, %v)", entries, ok)
	}
}

func TestTree_Children_NotExist(t *testing.T) {
	tree := sampleTree(t)
	if entries, ok := tree.Children("nope"); ok || entries != nil {
		t.Errorf("Children(missing): expected (nil, false), got (%v, %v)", entries, ok)
	}
}

// traversalCase captures one step in a traversal.
type traversalCase struct {
	path   string
	isLeaf bool
}

func collectTraversal(tree *fs.Tree[string]) (pre, post []traversalCase) {
	for path, e := range tree.PreOrder() {
		pre = append(pre, traversalCase{path, e.IsLeaf})
	}
	for path, e := range tree.PostOrder() {
		post = append(post, traversalCase{path, e.IsLeaf})
	}
	return
}

func TestTree_PreOrder(t *testing.T) {
	tree := sampleTree(t)
	pre, _ := collectTraversal(tree)

	want := []traversalCase{
		{".", false},
		{"a", false},
		{"a/x.txt", true},
		{"a/y.txt", true},
		{"b", false},
		{"b/sub", false},
		{"b/sub/z.txt", true},
		{"c.txt", true},
	}
	checkTraversal(t, "PreOrder", pre, want)
}

func TestTree_PostOrder(t *testing.T) {
	tree := sampleTree(t)
	_, post := collectTraversal(tree)

	want := []traversalCase{
		{"a/x.txt", true},
		{"a/y.txt", true},
		{"a", false},
		{"b/sub/z.txt", true},
		{"b/sub", false},
		{"b", false},
		{"c.txt", true},
		{".", false},
	}
	checkTraversal(t, "PostOrder", post, want)
}

func checkTraversal(t *testing.T, name string, got, want []traversalCase) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: got %d nodes, want %d\n  got:  %v\n  want: %v", name, len(got), len(want), got, want)
		return
	}
	for i, g := range got {
		w := want[i]
		if g.path != w.path || g.isLeaf != w.isLeaf {
			t.Errorf("%s[%d]: got {%q, %v}, want {%q, %v}", name, i, g.path, g.isLeaf, w.path, w.isLeaf)
		}
	}
}

func TestTree_PreOrder_EarlyTermination(t *testing.T) {
	tree := sampleTree(t)
	var got []string
	for path := range tree.PreOrder() {
		got = append(got, path)
		if len(got) == 3 {
			break
		}
	}
	if len(got) != 3 {
		t.Errorf("early stop: got %d items, want 3", len(got))
	}
	// First three in pre-order are ".", "a", "a/x.txt"
	want := []string{".", "a", "a/x.txt"}
	for i, p := range got {
		if p != want[i] {
			t.Errorf("item[%d] = %q, want %q", i, p, want[i])
		}
	}
}

func TestTree_PostOrder_EarlyTermination(t *testing.T) {
	tree := sampleTree(t)
	var got []string
	for path := range tree.PostOrder() {
		got = append(got, path)
		if len(got) == 3 {
			break
		}
	}
	if len(got) != 3 {
		t.Errorf("early stop: got %d items, want 3", len(got))
	}
	// First three in post-order are "a/x.txt", "a/y.txt", "a"
	want := []string{"a/x.txt", "a/y.txt", "a"}
	for i, p := range got {
		if p != want[i] {
			t.Errorf("item[%d] = %q, want %q", i, p, want[i])
		}
	}
}

func TestTree_Update(t *testing.T) {
	tree := sampleTree(t)

	if err := tree.Update("a/x.txt", "updated"); err != nil {
		t.Fatalf("Update: %v", err)
	}
	v, isLeaf, ok := tree.Get("a/x.txt")
	if !ok || !isLeaf || v != "updated" {
		t.Errorf("after Update: want (updated, true, true), got (%q, %v, %v)", v, isLeaf, ok)
	}
}

func TestTree_Update_NotExist(t *testing.T) {
	tree := sampleTree(t)
	if err := tree.Update("nope.txt", "x"); err == nil {
		t.Error("Update missing: expected error")
	}
}

func TestTree_Update_Dir(t *testing.T) {
	tree := sampleTree(t)
	if err := tree.Update("a", "x"); err == nil {
		t.Error("Update dir: expected error")
	}
}

func TestTree_Remove_Basic(t *testing.T) {
	tree := sampleTree(t)

	if err := tree.Remove("c.txt"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, _, ok := tree.Get("c.txt"); ok {
		t.Error("after Remove: node should not exist")
	}
}

func TestTree_Remove_PrunesEmptyAncestors(t *testing.T) {
	tree := sampleTree(t)

	// b/sub/z.txt is the only file under b; removing it should prune b/sub and b.
	if err := tree.Remove("b/sub/z.txt"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	for _, p := range []string{"b/sub/z.txt", "b/sub", "b"} {
		if _, _, ok := tree.Get(p); ok {
			t.Errorf("after Remove: %q should have been pruned", p)
		}
	}
}

func TestTree_Remove_PartialPrune(t *testing.T) {
	tree := sampleTree(t)

	// a has two files; removing one should leave the directory.
	if err := tree.Remove("a/x.txt"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, _, ok := tree.Get("a/x.txt"); ok {
		t.Error("after Remove: a/x.txt should not exist")
	}
	if _, isLeaf, ok := tree.Get("a"); !ok || isLeaf {
		t.Error("after Remove: directory a should still exist")
	}
	if _, isLeaf, ok := tree.Get("a/y.txt"); !ok || !isLeaf {
		t.Error("after Remove: a/y.txt should still exist")
	}
}

func TestTree_Remove_NotExist(t *testing.T) {
	tree := sampleTree(t)
	if err := tree.Remove("nope.txt"); err == nil {
		t.Error("Remove missing: expected error")
	}
}

func TestTree_Remove_Dir(t *testing.T) {
	tree := sampleTree(t)
	if err := tree.Remove("a"); err == nil {
		t.Error("Remove dir: expected error")
	}
}

func TestTree_Remove_InvalidPath(t *testing.T) {
	tree := sampleTree(t)
	for _, p := range []string{".", "", "/abs", "../escape"} {
		if err := tree.Remove(p); err == nil {
			t.Errorf("Remove(%q): expected error", p)
		}
	}
}

func TestTree_EmptyTree(t *testing.T) {
	tree := fs.NewTree[string]()

	pre, post := collectTraversal(tree)

	if len(pre) != 1 || pre[0].path != "." || pre[0].isLeaf {
		t.Errorf("PreOrder empty: want [{. false}], got %v", pre)
	}
	if len(post) != 1 || post[0].path != "." || post[0].isLeaf {
		t.Errorf("PostOrder empty: want [{. false}], got %v", post)
	}
}

package fs

import (
	"errors"
	iofs "io/fs"
	"iter"
	"slices"
	"strings"
)

// Entry is a node returned by Tree.Children and the traversal iterators.
// For interior (directory) nodes IsLeaf is false and Value is the zero value of V.
type Entry[V any] struct {
	Name   string
	Value  V
	IsLeaf bool
}

// Tree is a generic path-keyed tree. Values of type V are stored at leaf nodes
// identified by slash-separated paths following io/fs path conventions.
// Intermediate directory nodes are synthesised automatically by Add.
type Tree[V any] struct {
	root *treeNode[V]
}

// NewTree returns an empty Tree.
func NewTree[V any]() *Tree[V] {
	return &Tree[V]{root: &treeNode[V]{children: make(map[string]*treeNode[V])}}
}

// Add stores value at path. Returns an error if the path is invalid,
// a value already exists at that path, or a path component is a leaf node.
func (t *Tree[V]) Add(path string, value V) error {
	if !iofs.ValidPath(path) || path == "." {
		return errors.New("tree: invalid path: " + path)
	}
	cur := t.root
	var name string
	for part := range strings.SplitSeq(path, "/") {
		if name != "" {
			child, ok := cur.children[name]
			if !ok {
				child = &treeNode[V]{children: make(map[string]*treeNode[V])}
				cur.children[name] = child
			} else if child.isLeaf {
				return errors.New("tree: not a directory: " + name)
			}
			cur = child
		}
		name = part
	}
	if _, ok := cur.children[name]; ok {
		return errors.New("tree: already exists: " + path)
	}
	cur.children[name] = &treeNode[V]{value: value, isLeaf: true}
	return nil
}

// Get returns the value stored at path, whether the node is a leaf, and whether
// the path exists at all. Interior (directory) nodes return the zero value of V
// with isLeaf false; callers must check isLeaf before using the value.
func (t *Tree[V]) Get(path string) (value V, isLeaf bool, ok bool) {
	node := t.find(path)
	if node == nil {
		return value, false, false
	}
	return node.value, node.isLeaf, true
}

// Update replaces the value at path. Returns an error if the path does not
// exist or refers to a directory.
func (t *Tree[V]) Update(path string, value V) error {
	node := t.find(path)
	if node == nil {
		return errors.New("tree: not found: " + path)
	}
	if !node.isLeaf {
		return errors.New("tree: is a directory: " + path)
	}
	node.value = value
	return nil
}

// Remove deletes the leaf node at path and prunes any ancestor directories that
// become empty as a result. Returns an error if the path is invalid, does not
// exist, or refers to a directory.
//
// Calling Remove while a PreOrder or PostOrder iterator is active gives no
// guarantee about whether the removed node will be traversed or not.
func (t *Tree[V]) Remove(path string) error {
	if !iofs.ValidPath(path) || path == "." {
		return errors.New("tree: invalid path: " + path)
	}
	parts := strings.Split(path, "/")
	type step struct {
		parent *treeNode[V]
		name   string
	}
	steps := make([]step, len(parts))
	cur := t.root
	for i, name := range parts {
		steps[i] = step{cur, name}
		if i < len(parts)-1 {
			child, ok := cur.children[name]
			if !ok {
				return errors.New("tree: not found: " + path)
			}
			if child.isLeaf {
				return errors.New("tree: not a directory: " + name)
			}
			cur = child
		}
	}
	last := steps[len(steps)-1]
	target, ok := last.parent.children[last.name]
	if !ok {
		return errors.New("tree: not found: " + path)
	}
	if !target.isLeaf {
		return errors.New("tree: is a directory: " + path)
	}
	delete(last.parent.children, last.name)
	for i := len(steps) - 2; i >= 0; i-- {
		s := steps[i]
		if len(s.parent.children[s.name].children) == 0 {
			delete(s.parent.children, s.name)
		} else {
			break
		}
	}
	return nil
}

// Children returns the direct children of the directory node at path, sorted
// by name. Each entry's Name is the child's name within its parent, not a full
// path. Returns nil, false if path does not exist or is a leaf node.
func (t *Tree[V]) Children(path string) ([]Entry[V], bool) {
	node := t.find(path)
	if node == nil || node.isLeaf {
		return nil, false
	}
	names := sortedKeys(node.children)
	entries := make([]Entry[V], len(names))
	for i, n := range names {
		child := node.children[n]
		entries[i] = Entry[V]{Name: n, Value: child.value, IsLeaf: child.isLeaf}
	}
	return entries, true
}

// PreOrder returns an iterator that yields every node in pre-order (a node
// before its children). Each call yields the node's full path and its Entry.
// The root is yielded first as path ".".
func (t *Tree[V]) PreOrder() iter.Seq2[string, Entry[V]] {
	return func(yield func(string, Entry[V]) bool) {
		var walk func(node *treeNode[V], name, path string) bool
		walk = func(node *treeNode[V], name, path string) bool {
			if !yield(path, Entry[V]{Name: name, Value: node.value, IsLeaf: node.isLeaf}) {
				return false
			}
			for _, n := range sortedKeys(node.children) {
				if !walk(node.children[n], n, childPath(path, n)) {
					return false
				}
			}
			return true
		}
		walk(t.root, ".", ".")
	}
}

// PostOrder returns an iterator that yields every node in post-order (a node's
// children before the node itself). Each call yields the node's full path and
// its Entry. The root is yielded last as path ".".
func (t *Tree[V]) PostOrder() iter.Seq2[string, Entry[V]] {
	return func(yield func(string, Entry[V]) bool) {
		var walk func(node *treeNode[V], name, path string) bool
		walk = func(node *treeNode[V], name, path string) bool {
			for _, n := range sortedKeys(node.children) {
				if !walk(node.children[n], n, childPath(path, n)) {
					return false
				}
			}
			return yield(path, Entry[V]{Name: name, Value: node.value, IsLeaf: node.isLeaf})
		}
		walk(t.root, ".", ".")
	}
}

// find returns the node at path, or nil if not found.
func (t *Tree[V]) find(path string) *treeNode[V] {
	if path == "." {
		return t.root
	}
	cur := t.root
	for part := range strings.SplitSeq(path, "/") {
		child, ok := cur.children[part]
		if !ok {
			return nil
		}
		cur = child
	}
	return cur
}

type treeNode[V any] struct {
	value    V
	isLeaf   bool
	children map[string]*treeNode[V]
}

func sortedKeys[V any](m map[string]*treeNode[V]) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func childPath(parent, name string) string {
	if parent == "." {
		return name
	}
	return parent + "/" + name
}

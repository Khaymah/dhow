package gitproof_test

import (
	"testing"

	"github.com/Khaymah/dhow/internal/gitproof"
	"github.com/Khaymah/dhow/internal/gitproof/gitprooftest"
)

const fuzzMaxFile = 1 << 10

type fuzzSeed struct{ log, sha, path string }

func fuzzSeeds() []fuzzSeed {
	var seeds []fuzzSeed
	for _, f := range []gitproof.Format{gitproof.SHA1, gitproof.SHA256} {
		for _, c := range []struct {
			commit gitprooftest.Commit
			path   string
		}{
			{gitprooftest.File(f, ".dhow.yml", "name: x\n"), ".dhow.yml"},
			{gitprooftest.File(f, "ci/deep/pipeline.yml", "steps: []\n"), "ci/deep/pipeline.yml"},
			{gitprooftest.WithEntry(f, "link", gitproof.ModeSymlink, []byte("../x")), "link"},
			{gitprooftest.Empty(f), ".dhow.yml"},
		} {
			seeds = append(seeds, fuzzSeed{gitprooftest.Log(c.commit.Objects), c.commit.Sha, c.path})
		}
	}
	return seeds
}

func FuzzParseLog(f *testing.F) {
	for _, s := range fuzzSeeds() {
		f.Add([]byte(s.log))
	}
	f.Add([]byte("dhow-data:AAAA\n"))
	f.Add([]byte("dhow-object:blob\ndhow-data:!!!!\n"))
	f.Add([]byte("dhow-object:commit\r\ndhow-data:AA==\r\n"))
	f.Fuzz(func(t *testing.T, log []byte) {
		objects, err := gitproof.ParseLog(log)
		if err != nil {
			if objects != nil {
				t.Fatal("ParseLog returned objects together with an error")
			}
			return
		}
		if len(objects) > gitproof.MaxDepth+2 {
			t.Fatalf("ParseLog kept %d objects, past the limit", len(objects))
		}
	})
}

func FuzzProve(f *testing.F) {
	for _, s := range fuzzSeeds() {
		f.Add([]byte(s.log), s.sha, s.path)
	}
	f.Add([]byte{}, "", "")
	f.Add([]byte{}, "0000000000000000000000000000000000000000", "a//b")
	f.Fuzz(func(t *testing.T, log []byte, sha, path string) {
		objects, err := gitproof.ParseLog(log)
		if err != nil {
			return
		}
		proof, err := gitproof.Prove(sha, path, objects, fuzzMaxFile)
		if err != nil {
			if proof.Found || proof.Source != nil {
				t.Fatal("Prove returned a proof together with an error")
			}
			return
		}
		if len(proof.Source) > fuzzMaxFile {
			t.Fatalf("Prove returned %d bytes past the %d limit", len(proof.Source), fuzzMaxFile)
		}
		format, err := gitproof.FormatOf(sha)
		if err != nil {
			t.Fatalf("Prove accepted a commit id that FormatOf refuses: %v", err)
		}
		if len(objects) == 0 || objects[0].Kind != gitproof.KindCommit || format.ID(objects[0].Kind, objects[0].Data) != sha {
			t.Fatal("Prove accepted a first object that is not the commit named by the id")
		}
		if !proof.Found && proof.Source != nil {
			t.Fatal("a missing file came with a source")
		}
	})
}

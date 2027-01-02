// Package books reads ebook and audiobook files and sorts the files of a
// folder into books. It never writes, and never decides which book of the
// metadata server a file is: that is for the matching step, which gets a
// Folder from ReadFolder.
//
//	Folder             what one folder on disk holds
//	  Books []Book     one per book found, in path order
//	    Forms []Form   an epub, a pdf, a set of 80 mp3 files, one m4b
//	      Parts []Part the files, in playing order
//	      Hints        what the files say about themselves
//	      Doubts       what a person or the matching step should look at
//	    Names          what the folder and file names say
//	    Extras         pictures, cue sheets, notes, a pdf beside the audio
//	  Extras           the same, when they belong to no single book
//	  Refused          files that could not be read, each with why
//
// Tags are hints, not facts. Every Hint keeps its value as the file has it,
// with where it came from, and all values are kept when a file or its names
// contradict each other. Nothing here picks a winner.
//
// Lengths come from the files' own headers. A length of 0 is not known,
// which is no proof of anything: it must never count against a match.
//
// Files come from strangers. What is read of each is bounded (see the limits
// in read.go), nothing is unpacked to disk, no name inside a file is used as a
// path on disk, and no address inside a file is followed. A file that is
// broken, locked or past a limit gives a *Refusal.
package books

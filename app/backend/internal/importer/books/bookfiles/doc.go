// Package bookfiles makes small ebook and audiobook files for tests, when a
// test runs, so none are stored. Everything in them is made up; the names are
// those of the stand-in metadata server in app/tests/fakes/books.mjs.
//
// The epub, pdf, mobi, mp3 and AAC-LC m4b files are whole and open in ordinary
// readers and players (the audio is silence). An azw3 has the right headers and
// tags, but its text is not laid out the way a Kindle wants. An m4b with
// another AAC profile than AAC-LC only says so in its header.
//
// Go tests call Make, Write or a set of Sets. Browser tests run
// tools/bookfiles through app/tests/helpers/book-files.ts.
package bookfiles

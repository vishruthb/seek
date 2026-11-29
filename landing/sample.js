// The sample answer shown when no engine is connected. Its excerpts are copied
// from this project's own README; a Go test fails if they stop matching.
window.SEEK_SAMPLE = {
  sample: true,
  question: "How does seek keep quotes exact?",
  answer: {
    gist: "seek copies quoted sentences out of its database instead of letting the model write them, then has a second call check the result.",
    blocks: [
      {
        type: "quote",
        source: 1,
        kind: "para",
        permalink: "https://github.com/vishruthb/seek#how-an-answer-is-made",
        sentences: [
          { text: "The model never writes a quote." },
          { text: "It returns sentence ids, and seek copies those sentences from its database.", emphasis: true }
        ]
      },
      { type: "connection", text: "The same section says what the model is allowed to add." },
      {
        type: "quote",
        source: 1,
        kind: "para",
        permalink: "https://github.com/vishruthb/seek#how-an-answer-is-made",
        sentences: [
          { text: "The only generated text is a one-sentence summary and the short lines that link one quote to the next.", emphasis: true },
          { text: "It is always set apart from the quotes." }
        ]
      },
      {
        type: "quote",
        source: 1,
        kind: "para",
        permalink: "https://github.com/vishruthb/seek#how-an-answer-is-made",
        sentences: [
          { text: "A second model call checks the answer against the source passages." },
          { text: "It removes a summary or linking line the sources do not support, and quotes that would mislead out of context.", emphasis: true }
        ]
      }
    ],
    sources: [
      { n: 1, title: "seek README", url: "https://github.com/vishruthb/seek#readme", domain: "github.com", kind: "article", license: "MIT" }
    ],
    check: { verified: true, removed: 0, repaired: 0 }
  }
};

// The sample answer shown when no engine is connected. Its excerpts are copied
// from this project's own README; a Go test fails if they stop matching.
window.SEEK_SAMPLE = {
  sample: true,
  question: "How does seek keep quotes exact?",
  answer: {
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
          { text: "The only generated text is the short connecting lines between excerpts, and they are always marked.", emphasis: true }
        ]
      },
      {
        type: "quote",
        source: 1,
        kind: "para",
        permalink: "https://github.com/vishruthb/seek#how-an-answer-is-made",
        sentences: [
          { text: "A second model call checks the arrangement against the source passages." },
          { text: "It removes connections the sources do not support and excerpts that would mislead out of context.", emphasis: true }
        ]
      }
    ],
    sources: [
      { n: 1, title: "seek README", url: "https://github.com/vishruthb/seek#readme", domain: "github.com", kind: "article", license: "MIT" }
    ],
    check: { verified: true, removed: 0, repaired: 0 }
  }
};

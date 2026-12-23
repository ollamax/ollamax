import React from "react";

// Streams the "currently streaming" flag down to markdown subcomponents
// (such as CodeBlock) so expensive syntax highlighting can be deferred until
// streaming finishes, without re-parsing props through every renderer.
export const MarkdownStreamingContext = React.createContext(false);

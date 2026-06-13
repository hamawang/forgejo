import {AnsiUp} from 'ansi_up';

const replacements = [
  [/\x1b\[\d+[A-H]/g, ''], // Move cursor, treat them as no-op
  [/\x1bM/g, ''], // Move cursor one line up, threat them as no-op.
  [/\x1b\[\d?[JK]/g, '\r'], // Erase display/line, treat them as a Carriage Return
  [/\x1b\]9;\d+.*?(\x07|\x1b\\)/g, ''], // ConEmu, treat them as no-op.
];

// render ANSI to HTML
export function renderAnsi(line) {
  // create a fresh ansi_up instance because otherwise previous renders can influence
  // the output of future renders, because ansi_up is stateful and remembers things like
  // unclosed opening tags for colors.
  const ansi_up = new AnsiUp();
  ansi_up.use_classes = true;

  if (line.endsWith('\r\n')) {
    line = line.substring(0, line.length - 2);
  } else if (line.endsWith('\n')) {
    line = line.substring(0, line.length - 1);
  }

  if (line.includes('\x1b')) {
    for (const [regex, replacement] of replacements) {
      line = line.replace(regex, replacement);
    }
  }

  if (!line.includes('\r')) {
    return ansi_up.ansi_to_html(line);
  }

  // handle "\rReading...1%\rReading...5%\rReading...100%",
  // convert it into a multiple-line string: "Reading...1%\nReading...5%\nReading...100%"
  const lines = [];
  for (const part of line.split('\r')) {
    if (part === '') continue;
    const partHtml = ansi_up.ansi_to_html(part);
    if (partHtml !== '') {
      lines.push(partHtml);
    }
  }

  // the log message element is with "white-space: break-spaces;", so use "\n" to break lines
  return lines.join('\n');
}

// The pattern matches http and https URLs only. Other schemes and scheme-less text stay as plain text.
const urlRegex = /https?:\/\/[^\s<>"']+/gi;
// Punctuation that commonly trails a URL in prose without being part of it (the period in "see https://example.com.").
const trailingPunctuation = new Set(['.', ',', ';', ':', '!', '?']);
// Closing brackets mapped to their opening counterpart, used to keep balanced brackets inside the URL.
const closingBrackets = {
  ')': '(',
  ']': '[',
  '}': '{',
};

// Reports whether value holds an unbalanced opening bracket that matches the trailing close bracket. When
// it does, the trailing bracket belongs to the URL (the closing paren in a Wikipedia "..._(disambiguation)"
// link). Otherwise it is surrounding punctuation, as in "(see https://example.com)".
function hasMatchingOpeningBracket(value, close) {
  const open = closingBrackets[close];
  let balance = 0;
  // The trailing bracket itself is skipped, hence length - 1.
  for (let i = 0; i < value.length - 1; i++) {
    const char = value[i];
    if (char === open) {
      balance++;
    } else if (char === close && balance > 0) {
      balance--;
    }
  }
  return balance > 0;
}

// Strips trailing punctuation and unbalanced closing brackets off the matched URL so they remain plain
// text after the link. Returns the cleaned href and the stripped suffix to re-append.
function trimUrl(url) {
  let end = url.length;
  while (end > 0) {
    const char = url[end - 1];
    if (trailingPunctuation.has(char)) {
      end--;
    } else if (closingBrackets[char] && !hasMatchingOpeningBracket(url.slice(0, end), char)) {
      end--;
    } else {
      break;
    }
  }
  return {
    href: url.slice(0, end),
    suffix: url.slice(end),
  };
}

// Replaces a single text node with a fragment in which every URL becomes an anchor element. Building DOM
// nodes rather than concatenating an HTML string means the surrounding text is never reparsed as HTML, so
// already-escaped content stays escaped.
function linkifyTextNode(node) {
  const text = node.nodeValue;
  const fragment = document.createDocumentFragment();
  let lastIndex = 0;
  let hasLink = false;

  for (const match of text.matchAll(urlRegex)) {
    const url = match[0];
    const index = match.index;
    const {href, suffix} = trimUrl(url);
    if (!href) continue;

    // Text between the previous match and this URL.
    fragment.append(document.createTextNode(text.slice(lastIndex, index)));

    const link = document.createElement('a');
    link.setAttribute('href', href);
    link.textContent = href;
    link.setAttribute('target', '_blank');
    link.setAttribute('rel', 'noopener noreferrer nofollow');
    fragment.append(link);

    // Punctuation trimmed off the URL stays as plain text immediately after the link.
    if (suffix) {
      fragment.append(document.createTextNode(suffix));
    }

    lastIndex = index + url.length;
    hasLink = true;
  }

  // A node that held no URL is left untouched.
  if (!hasLink) return;

  fragment.append(document.createTextNode(text.slice(lastIndex)));
  node.replaceWith(fragment);
}

// Linkifies the text nodes of already-rendered ANSI HTML, leaving the existing markup (color spans) intact.
// A <template> parses the HTML without running scripts or loading resources.
function linkifyRenderedAnsi(html) {
  const template = document.createElement('template');
  template.innerHTML = html;

  // The text nodes are collected before any replacement, because linkifyTextNode swaps them out and
  // mutating the tree mid-walk would make the TreeWalker skip or revisit nodes.
  const walker = document.createTreeWalker(template.content, NodeFilter.SHOW_TEXT);
  const nodes = [];
  while (walker.nextNode()) {
    nodes.push(walker.currentNode);
  }
  for (const node of nodes) {
    linkifyTextNode(node);
  }

  return template.innerHTML;
}

// Renders ANSI to HTML like renderAnsi, then turns plain-text http(s) URLs into clickable links.
export function renderAnsiWithLinks(line) {
  return linkifyRenderedAnsi(renderAnsi(line));
}

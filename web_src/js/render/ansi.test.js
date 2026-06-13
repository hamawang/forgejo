import {renderAnsi, renderAnsiWithLinks} from './ansi.js';

test('renderAnsi', () => {
  expect(renderAnsi('abc')).toEqual('abc');
  expect(renderAnsi('abc\n')).toEqual('abc');
  expect(renderAnsi('abc\r\n')).toEqual('abc');
  expect(renderAnsi('\r')).toEqual('');
  expect(renderAnsi('\rx\rabc')).toEqual('x\nabc');
  expect(renderAnsi('\rabc\rx\r')).toEqual('abc\nx');
  expect(renderAnsi('\x1b[30mblack\x1b[37mwhite')).toEqual('<span class="ansi-black-fg">black</span><span class="ansi-white-fg">white</span>'); // unclosed
  expect(renderAnsi('<script>')).toEqual('&lt;script&gt;');
  expect(renderAnsi('\x1b[1A\x1b[2Ktest\x1b[1B\x1b[1A\x1b[2K')).toEqual('test');
  expect(renderAnsi('\x1b[1A\x1b[2K\rtest\r\x1b[1B\x1b[1A\x1b[2K')).toEqual('test');
  expect(renderAnsi('\x1b[1A\x1b[2Ktest\x1b[1B\x1b[1A\x1b[2K')).toEqual('test');
  expect(renderAnsi('\x1b[1A\x1b[2K\rtest\r\x1b[1B\x1b[1A\x1b[2K')).toEqual('test');

  // treat "\033[0K" and "\033[0J" (Erase display/line) as "\r", then it will be covered to "\n" finally.
  expect(renderAnsi('a\x1b[Kb\x1b[2Jc')).toEqual('a\nb\nc');
  expect(renderAnsi('\x1b[48;5;88ma\x1b[38;208;48;5;159mb\x1b[m')).toEqual(`<span style="background-color:rgb(135,0,0)">a</span><span style="background-color:rgb(175,255,255)">b</span>`);

  expect(renderAnsi('\x1b]9;4;0\x07')).toEqual('');
  expect(renderAnsi('\x1b]9;4;1;25\x07compiling main.zig')).toEqual('compiling main.zig');
  expect(renderAnsi('\x1b]9;4;1;25\x1b\\compiling main.zig')).toEqual('compiling main.zig');
  expect(renderAnsi('\x1b]9;4;3\x07waiting...')).toEqual('waiting...');
  expect(renderAnsi('\x1b]9;1;500\x07sleeping...')).toEqual('sleeping...');
  expect(renderAnsi('\x1b]9;4;3\x07waiting...\x1b]9;4;3\x07')).toEqual('waiting...');
  expect(renderAnsi('\x1b]9;12\x07')).toEqual('');
  expect(renderAnsi('\x1b]9;4;1;25\x07\x1bMcompiling main.zig')).toEqual('compiling main.zig');
});

function renderLinked(line) {
  const div = document.createElement('div');
  div.innerHTML = renderAnsiWithLinks(line);
  return div;
}

test('renderAnsiWithLinks', () => {
  // An http(s) URL becomes a link that keeps the query string and fragment and carries safe link attributes.
  let div = renderLinked('See https://example.com/path?x=1#frag');
  let link = div.querySelector('a');
  expect(link.getAttribute('href')).toEqual('https://example.com/path?x=1#frag');
  expect(link.textContent).toEqual('https://example.com/path?x=1#frag');
  expect(link.getAttribute('target')).toEqual('_blank');
  expect(link.getAttribute('rel')).toEqual('noopener noreferrer nofollow');
  expect(div.textContent).toEqual('See https://example.com/path?x=1#frag');
  expect(renderLinked('See http://example.com').querySelector('a').getAttribute('href')).toEqual('http://example.com');

  // Multiple URLs on one line are all linked.
  div = renderLinked('See https://example.com/a and http://example.test/b');
  expect(Array.from(div.querySelectorAll('a'), (a) => a.getAttribute('href'))).toEqual(['https://example.com/a', 'http://example.test/b']);

  // Trailing punctuation stays as plain text outside the href.
  div = renderLinked('See https://example.com/path).,;:!? now');
  expect(div.querySelector('a').getAttribute('href')).toEqual('https://example.com/path');
  expect(div.textContent).toEqual('See https://example.com/path).,;:!? now');

  // A balanced closing bracket is kept as part of the URL.
  expect(renderLinked('See https://example.com/foo_(bar) end').querySelector('a').getAttribute('href')).toEqual('https://example.com/foo_(bar)');

  // HTML in the log message stays escaped, so a URL next to it is not turned into live markup.
  div = renderLinked('<script>https://example.com</script>');
  expect(div.querySelector('script')).toBeNull();
  expect(div.innerHTML).toContain('&lt;script&gt;');
  expect(div.querySelector('a').getAttribute('href')).toEqual('https://example.com');
  expect(div.textContent).toEqual('<script>https://example.com</script>');

  // ANSI color spans around a URL are preserved.
  link = renderLinked('\x1b[31mhttps://example.com/path\x1b[0m').querySelector('span.ansi-red-fg a');
  expect(link.getAttribute('href')).toEqual('https://example.com/path');

  // Non-http(s) schemes and scheme-less text are left untouched.
  const plain = 'www.example.com ftp://example.com mailto:test@example.com /relative';
  div = renderLinked(plain);
  expect(div.querySelectorAll('a').length).toEqual(0);
  expect(div.textContent).toEqual(plain);
});

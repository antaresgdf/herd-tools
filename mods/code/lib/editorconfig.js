// .editorconfig (https://spec.editorconfig.org): the properties an editor
// applies to a file, from the .editorconfig files above it.

// parse reads one .editorconfig: {root, sections: [{glob, props}]}.
export function parse(text) {
  const out = { root: false, sections: [] };
  let section = null;
  for (const raw of text.split(/\r?\n/)) {
    const line = raw.trim();
    if (!line || line[0] === "#" || line[0] === ";") continue;
    const head = /^\[(.*)\]$/.exec(line);
    if (head) { section = { glob: head[1], props: {} }; out.sections.push(section); continue; }
    const eq = line.indexOf("=");
    if (eq < 0) continue;
    const key = line.slice(0, eq).trim().toLowerCase();
    const value = line.slice(eq + 1).trim();
    if (!section) { if (key === "root") out.root = value.toLowerCase() === "true"; continue; }
    section.props[key] = value.toLowerCase();
  }
  return out;
}

// globToRegExp converts an EditorConfig glob, matched against the path
// relative to the .editorconfig's folder. A glob without "/" matches a file
// name in any folder.
export function globToRegExp(glob) {
  const anywhere = !glob.includes("/");
  let g = glob.startsWith("/") ? glob.slice(1) : glob;
  let re = "", i = 0, braces = 0;
  while (i < g.length) {
    const c = g[i];
    if (c === "*" && g[i + 1] === "*") { re += ".*"; i += 2; continue; }
    if (c === "*") re += "[^/]*";
    else if (c === "?") re += "[^/]";
    else if (c === "[") {
      const end = g.indexOf("]", i);
      if (end < 0) re += "\\[";
      else { re += "[" + g.slice(i + 1, end).replace(/^!/, "^").replace(/\\/g, "\\\\") + "]"; i = end; }
    } else if (c === "{") {
      const end = g.indexOf("}", i);
      const range = end > 0 && /^(-?\d+)\.\.(-?\d+)$/.exec(g.slice(i + 1, end));
      if (range) {
        const [a, b] = [Number(range[1]), Number(range[2])].sort((x, y) => x - y);
        const nums = [];
        for (let n = a; n <= b && nums.length < 1000; n++) nums.push(n);
        re += `(?:${nums.join("|")})`;
        i = end;
      } else if (end > 0 && g.slice(i + 1, end).includes(",")) { re += "(?:"; braces++; }
      else re += "\\{";
    } else if (c === "}" && braces) { re += ")"; braces--; }
    else if (c === "," && braces) re += "|";
    else if (c === "\\" && i + 1 < g.length) { re += "\\" + g[i + 1]; i++; }
    else re += c.replace(/[.+^$()|]/g, "\\$&");
    i++;
  }
  return new RegExp(`^${anywhere ? "(?:.*/)?" : ""}${re}$`);
}

// resolve applies the .editorconfig files found for a file, nearest last:
// files is [{dir, text}] ordered from the file's folder upwards. A file with
// root = true stops the search. Returns the editor's view of the props.
export function resolve(path, files) {
  const chain = [];
  for (const f of files) {
    const parsed = parse(f.text);
    chain.unshift({ dir: f.dir, parsed });
    if (parsed.root) break;
  }
  const props = {};
  for (const { dir, parsed } of chain) {
    const rel = path.startsWith(dir + "/") ? path.slice(dir.length + 1) : null;
    if (rel === null) continue;
    for (const s of parsed.sections) if (globToRegExp(s.glob).test(rel)) Object.assign(props, s.props);
  }
  return editorSettings(props);
}

function editorSettings(p) {
  const size = p.indent_size === "tab" ? Number(p.tab_width) : Number(p.indent_size ?? p.tab_width);
  return {
    tabs: p.indent_style === "tab" ? true : p.indent_style === "space" ? false : null,
    size: Number.isInteger(size) && size >= 1 && size <= 16 ? size : null,
    eol: p.end_of_line === "crlf" ? "\r\n" : p.end_of_line === "lf" ? "\n" : null,
    insertFinalNewline: p.insert_final_newline === "true" ? true : p.insert_final_newline === "false" ? false : null,
    trimTrailingWhitespace: p.trim_trailing_whitespace === "true",
  };
}

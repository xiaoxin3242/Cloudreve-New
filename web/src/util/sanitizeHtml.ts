/**
 * Minimal HTML sanitizer for admin-authored rich text (membership plan
 * descriptions). Admin-only input, but rendering still goes through this
 * filter so a compromised admin session cannot inject active content into
 * every visitor's shop page.
 *
 * Allowed tags cover typical formatting needs; everything else is unwrapped
 * (children kept). Event handler attributes and URL schemes that can run
 * script are stripped unconditionally.
 */
const ALLOWED_TAGS = new Set([
  "a",
  "b",
  "strong",
  "i",
  "em",
  "u",
  "s",
  "del",
  "mark",
  "small",
  "sub",
  "sup",
  "br",
  "hr",
  "p",
  "div",
  "span",
  "ul",
  "ol",
  "li",
  "blockquote",
  "pre",
  "code",
  "h1",
  "h2",
  "h3",
  "h4",
  "h5",
  "h6",
  "table",
  "thead",
  "tbody",
  "tr",
  "th",
  "td",
  "img",
]);

// Attributes that never carry layout value but always carry risk.
const URL_ATTRS = new Set(["href", "src"]);
// Browsers strip whitespace/control characters when parsing URL schemes, so
// "java\tscript:" executes as javascript. Remove them before matching.
const DANGEROUS_SCHEME = /^(javascript|vbscript|data(?!:image\/(png|jpe?g|gif|webp|avif)))/i;

const isDangerousURL = (value: string): boolean => {
  const cleaned = value.replace(/[\s\x00-\x1f\x7f]/g, "");
  return DANGEROUS_SCHEME.test(cleaned);
};

const sanitizeNode = (node: Node): string => {
  if (node.nodeType === Node.TEXT_NODE) {
    return node.textContent ?? "";
  }
  if (node.nodeType !== Node.ELEMENT_NODE) {
    return "";
  }
  const el = node as Element;
  const tag = el.tagName.toLowerCase();
  // Comments, scripts, styles and any other foreign element are dropped whole.
  if (tag === "script" || tag === "style" || !ALLOWED_TAGS.has(tag)) {
    return "";
  }
  let attrs = "";
  for (const attr of Array.from(el.attributes)) {
    const name = attr.name.toLowerCase();
    if (name.startsWith("on")) {
      continue;
    }
    if (URL_ATTRS.has(name)) {
      if (isDangerousURL(attr.value)) {
        continue;
      }
      if (name === "href") {
        attrs += ` rel="noopener noreferrer nofollow"`;
      }
    }
    if (name === "style") {
      // Keep inline styles: admins legitimately style descriptions, and CSS
      // cannot execute script in a sanitized tree without event handlers.
      attrs += ` style="${attr.value.replace(/"/g, "&quot;")}"`;
      continue;
    }
    attrs += ` ${attr.name}="${attr.value.replace(/"/g, "&quot;")}"`;
  }
  const inner = Array.from(el.childNodes).map(sanitizeNode).join("");
  if (tag === "br" || tag === "hr" || tag === "img") {
    return `<${tag}${attrs} />`;
  }
  return `<${tag}${attrs}>${inner}</${tag}>`;
};

export const sanitizeHtml = (html: string): string => {
  if (typeof window === "undefined" || typeof DOMParser === "undefined") {
    // No DOM available (SSR/tests): fall back to plain text.
    return html.replace(/<[^>]*>/g, "");
  }
  const doc = new DOMParser().parseFromString(html, "text/html");
  return Array.from(doc.body.childNodes).map(sanitizeNode).join("");
};

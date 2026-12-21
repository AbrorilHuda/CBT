import katex from 'katex';

const TEX_TOKEN_RE = /\\\[([\s\S]+?)\\\]|\\\(([\s\S]+?)\\\)/g;
const HTML_TAG_SPLIT_RE = /(<[^>]+>)/g;

function decodeBasicEntities(s: string): string {
  return s
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&amp;/g, '&')
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'");
}

function renderTexInTextSegment(segment: string): string {
  if (!segment.includes('\\(') && !segment.includes('\\[')) {
    return segment;
  }
  return segment.replace(TEX_TOKEN_RE, (_match, displayTex?: string, inlineTex?: string) => {
    const isDisplay = displayTex !== undefined;
    const rawFormula = decodeBasicEntities(isDisplay ? displayTex! : inlineTex!);
    try {
      return katex.renderToString(rawFormula, {
        displayMode: isDisplay,
        throwOnError: false,
        strict: false,
        trust: false,
      });
    } catch {
      return rawFormula;
    }
  });
}

/**
 * Renders TeX delimiters \(...\) and \[...\] inside server-sanitized HTML
 * without altering any HTML tags or attributes.
 */
export function renderSanitizedMathHTML(html: string): string {
  if (!html) return '';
  if (!html.includes('\\(') && !html.includes('\\[')) {
    return html;
  }
  const parts = html.split(HTML_TAG_SPLIT_RE);
  for (let i = 0; i < parts.length; i++) {
    const part = parts[i];
    if (!part || part.startsWith('<')) continue;
    parts[i] = renderTexInTextSegment(part);
  }
  return parts.join('');
}

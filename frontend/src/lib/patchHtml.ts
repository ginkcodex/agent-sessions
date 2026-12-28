const shown = new WeakMap<Element, { markup: string; node: ChildNode }[]>();

/**
 * Sets container's content to html, keeping the leading top-level nodes whose
 * markup is the same as at the last call, so a reply that grows is laid out
 * from its first changed block only. Changes inside a kept node stay.
 */
export function patchHtml(container: Element, html: string): void {
  const template = container.ownerDocument.createElement('template');
  template.innerHTML = html;
  const next = Array.from(template.content.childNodes, (node) => ({
    markup: node.nodeType === 1 ? (node as Element).outerHTML : `${node.nodeType} ${node.textContent}`,
    node,
  }));
  const last = shown.get(container) ?? [];
  let same = 0;
  while (same < next.length && next[same].markup === last[same]?.markup && container.childNodes[same] === last[same].node) {
    next[same].node = last[same].node;
    same++;
  }
  while (container.childNodes.length > same) container.lastChild!.remove();
  container.append(...next.slice(same).map((entry) => entry.node));
  shown.set(container, next);
}

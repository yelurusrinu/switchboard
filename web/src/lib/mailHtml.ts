/**
 * An email's HTML as it should be copied: only the message itself, with its own formatting, and nothing a paste target
 * could run or choke on. Mail is untrusted, so scripts, event handlers and javascript: links are removed, and so are
 * the tracking pixels (images that are 1px) the sender put in.
 *
 * Pictures that point at the app's own attachment download (what the reader shows for cid: images) are kept as they
 * are; a pasted picture that cannot be fetched from the other app shows as a broken image, which is the same as
 * copying from any web page.
 */
export function copyableMailHtml(html: string): string {
  const doc = new DOMParser().parseFromString(html, 'text/html');
  doc.querySelectorAll('script,style,meta,title,link,base,iframe,object,embed,form').forEach((n) => n.remove());
  doc.querySelectorAll('*').forEach((el) => {
    for (const a of Array.from(el.attributes)) {
      if (/^on/i.test(a.name)) el.removeAttribute(a.name);
      else if ((a.name === 'href' || a.name === 'src') && /^\s*javascript:/i.test(a.value)) el.removeAttribute(a.name);
    }
  });
  doc.querySelectorAll('img').forEach((img) => {
    const w = Number(img.getAttribute('width'));
    const h = Number(img.getAttribute('height'));
    if ((w === 1 && h === 1) || (w === 0 && h === 0)) img.remove();
  });
  return doc.body.innerHTML.trim();
}

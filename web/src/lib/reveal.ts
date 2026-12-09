/**
 * Brings `el` into view inside the nearest box that scrolls, and leaves the
 * page where it is: `scrollIntoView` would move the page as well. Meant as a
 * ref: `ref={selected ? reveal : undefined}` runs when the row gets selected.
 */
export function reveal(el: HTMLElement | null) {
  for (let box = el?.parentElement; el && box; box = box.parentElement) {
    if (box.scrollHeight <= box.clientHeight || !/auto|scroll/.test(getComputedStyle(box).overflowY)) continue;
    const a = el.getBoundingClientRect();
    const b = box.getBoundingClientRect();
    // Out of sight: to the middle of the box.
    if (a.top < b.top || a.bottom > b.bottom) box.scrollTop += a.top - b.top - (b.height - a.height) / 2;
    return;
  }
}

// Shows each time on the page in the viewer's own time zone. Without this
// script the page shows them in UTC.
for (const el of document.querySelectorAll("time[datetime]")) {
  const t = new Date(el.dateTime);
  if (!isNaN(t)) {
    el.textContent = t.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
  }
}

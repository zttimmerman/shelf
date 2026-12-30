// Shows each time on the page in the viewer's own time zone. Without this
// script the page shows them in UTC.
for (const el of document.querySelectorAll("time[datetime]")) {
  const t = new Date(el.dateTime);
  if (!isNaN(t)) {
    el.textContent = t.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
  }
}

// Says so when the browser cannot show the photo.
const photo = document.querySelector("img.photo");
if (photo) {
  photo.addEventListener("error", () => {
    photo.hidden = true;
    document.getElementById("broken").hidden = false;
  });
  // It may have failed before this script ran. Loading it again tells for sure:
  // a good SVG with no size of its own can have a width of 0 too.
  if (photo.complete && photo.naturalWidth === 0) {
    photo.src = photo.src;
  }
}

// Says so when the browser cannot play the file. The player stays: it may have
// failed in mid-film, with a part that still plays.
const player = document.querySelector(".player");
if (player) {
  const say = () => {
    document.getElementById("broken").hidden = false;
  };
  player.addEventListener("error", say);
  if (player.error) { // it failed before this script ran
    say();
  }
}

// Takes away a thumbnail that fails, so that its placeholder shows.
for (const img of document.querySelectorAll(".thumb img")) {
  img.addEventListener("error", () => {
    img.hidden = true;
  });
  // As above, for one that failed before this script ran.
  if (img.complete && img.naturalWidth === 0) {
    img.src = img.src;
  }
}

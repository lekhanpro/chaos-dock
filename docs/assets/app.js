(() => {
  const targets = document.querySelectorAll(".reveal");
  if (!("IntersectionObserver" in window) || targets.length === 0) {
    return;
  }

  // Content is only hidden for the reveal effect once this script is running.
  document.documentElement.classList.add("js");

  const observer = new IntersectionObserver(
    (entries, obs) => {
      entries.forEach((entry) => {
        if (!entry.isIntersecting) {
          return;
        }
        entry.target.classList.add("in-view");
        obs.unobserve(entry.target);
      });
    },
    { rootMargin: "0px 0px -8% 0px" },
  );

  targets.forEach((el, idx) => {
    el.style.transitionDelay = `${Math.min(idx * 70, 300)}ms`;
    observer.observe(el);
  });
})();


// Match the portal's AuthDialog: a short exit, softer entrance, and smooth height changes.
function createStepTransition(container, steps, initial) {
  const exitMs = 150, enterMs = 300;
  let current = initial, target = initial, timer = 0, frame = 0;
  const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)');
  const resize = new ResizeObserver(() => {
    if (container.style.height) container.style.height = steps[current].offsetHeight + 'px';
  });
  resize.observe(steps[current]);

  function cancel() {
    clearTimeout(timer);
    cancelAnimationFrame(frame);
  }
  function focusStep(element) {
    if (!container.hidden) (element || steps[current].querySelector('[data-step-heading]'))?.focus({preventScroll:true});
  }
  function finish(element) {
    container.style.height = '';
    focusStep(element);
  }
  function select(next) {
    steps[current].hidden = true;
    steps[current].inert = false;
    resize.unobserve(steps[current]);
    current = next;
    steps[current].hidden = false;
    resize.observe(steps[current]);
  }

  return {
    show(next, {back = false, focus} = {}) {
      if (!steps[next] || target === next) return;
      cancel();
      target = next;
      container.dataset.direction = back ? 'back' : 'forward';

      // Reversing during the exit returns smoothly to the still-visible step.
      if (current === next) {
        steps[current].dataset.phase = 'idle';
        steps[current].inert = false;
        if (reducedMotion.matches || container.hidden) finish(focus);
        else timer = setTimeout(() => finish(focus), enterMs);
        return;
      }
      if (reducedMotion.matches || container.hidden) {
        select(next);
        steps[current].dataset.phase = 'idle';
        steps[current].inert = false;
        finish(focus);
        return;
      }

      container.style.height = steps[current].offsetHeight + 'px';
      steps[current].inert = true;
      steps[current].dataset.phase = 'out';
      timer = setTimeout(() => {
        select(next);
        steps[current].inert = true;
        steps[current].dataset.phase = 'in';
        container.style.height = steps[current].offsetHeight + 'px';
        frame = requestAnimationFrame(() => {
          frame = requestAnimationFrame(() => {
            steps[current].dataset.phase = 'idle';
            steps[current].inert = false;
            timer = setTimeout(() => finish(focus), enterMs);
          });
        });
      }, exitMs);
    },
    destroy() {
      cancel();
      resize.disconnect();
      container.style.height = '';
      steps[current].dataset.phase = 'idle';
      steps[current].inert = false;
    },
  };
}

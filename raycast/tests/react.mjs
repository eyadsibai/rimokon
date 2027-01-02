// A stand-in for React, for the tests alone: Raycast brings its own and no package
// here can draw. It has the three hooks that the extension uses, and like React it
// keeps a component's state by its place, draws again after a change, and runs the
// effects after drawing.

let drawing; // the component being drawn, and the effects to run afterwards

// What a hook keeps from one drawing to the next.
function kept(make) {
  if (!drawing) throw new Error("A hook was called outside a component");
  const { component } = drawing;
  const place = component.hooks++;
  component.kept[place] ??= make(component);
  return component.kept[place];
}

export function useRef(initial) {
  return kept(() => ({ current: initial }));
}

export function useState(initial) {
  const state = kept((component) => ({
    value: typeof initial === "function" ? initial() : initial,
    set(next) {
      const value = typeof next === "function" ? next(state.value) : next;
      if (component.gone || Object.is(value, state.value)) return;
      state.value = value;
      component.changed();
    },
  }));
  return [state.value, state.set];
}

export function useEffect(effect, deps) {
  const last = kept(() => ({}));
  if (!deps || !last.deps || deps.some((d, i) => !Object.is(d, last.deps[i])))
    drawing.effects.push(() => {
      last.end?.();
      last.end = effect();
    });
  last.deps = deps;
}

const fragment = Symbol.for("react.fragment");
const isElement = (value) =>
  value?.$$typeof === Symbol.for("react.transitional.element");

// draw keeps the component's drawing up to date: shown(tree) is called after each
// one. A tree is made of what Raycast shows (see raycast.mjs): its name and its
// properties, with the elements among these drawn too.
export function draw(element, shown) {
  let components = new Map();
  let waiting = false;
  let ended = false;

  function expand(node, place, now, effects) {
    if (node === null || node === undefined || typeof node === "boolean")
      return [];
    if (Array.isArray(node))
      return node.flatMap((child, i) =>
        expand(child, `${place}/${child?.key ?? i}`, now, effects),
      );
    if (!isElement(node)) return [String(node)];
    const { type, props } = node;
    if (type === fragment) return expand(props.children, place, now, effects);
    if (type.shown) {
      const view = { shown: type.shown, children: [] };
      for (const [name, value] of Object.entries(props)) {
        const drawn = () => expand(value, `${place}.${name}`, now, effects);
        if (name === "children") view.children = drawn();
        else view[name] = isElement(value) ? drawn()[0] : value;
      }
      return [view];
    }
    let component = components.get(place);
    if (component?.type !== type)
      component = { type, kept: [], changed: () => changed() };
    now.set(place, component);
    component.hooks = 0;
    const outer = drawing;
    drawing = { component, effects };
    let drawn;
    try {
      drawn = type(props);
    } finally {
      drawing = outer;
    }
    return expand(drawn, `${place}>`, now, effects);
  }

  function update() {
    if (ended) return;
    const now = new Map();
    const effects = [];
    const [tree] = expand(element, "", now, effects);
    for (const [place, component] of components)
      if (now.get(place) !== component) end(component);
    components = now;
    for (const effect of effects) effect();
    shown(tree);
  }

  // Several changes at once make one new drawing.
  function changed() {
    if (waiting) return;
    waiting = true;
    queueMicrotask(() => {
      waiting = false;
      update();
    });
  }

  function end(component) {
    component.gone = true;
    for (const hook of component.kept) hook.end?.();
  }

  update();
  return () => {
    ended = true;
    for (const component of components.values()) end(component);
  };
}

// The target of the navigation in flight. During the first navigation the router's
// current route is still the one it came from (`/` or `/callback?...`), so a 401
// raised by the guard's own request needs this to return to the right place.
let target = null
export const getPendingTarget = () => target
export const setPendingTarget = (path) => { target = path }

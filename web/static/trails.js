// The trails there are, for the menu on the start screen and on the phone: the name the server knows, the label,
// the length of a lap, a small picture and the module that draws it. Only the picked trail's module loads.
export const TRAILS = [
  { name: 'lake', label: 'Mountain lake', lengthM: 1000, picture: 'trail/mountains.webp', module: './trail.js' },
  { name: 'canyon', label: 'Desert canyon', lengthM: 1000, picture: 'trail/mesas.webp', module: './canyon-trail.js' },
];
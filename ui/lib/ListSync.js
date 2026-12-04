.pragma library

// List synchronization: convert one list of ids to another with minimal
// operations that QML ListModel can apply in order.

// planSync returns an array of operations to transform oldIds to newIds.
// Each op is {op:"remove",index} or {op:"insert",index,id} or {op:"move",from,to}.
// Applying them in order to oldIds must yield newIds. Runs in O(n log n):
// removes and inserts, then moves, each tracked with a Fenwick tree instead
// of indexOf, so an unchanged list costs the same whether n is 10 or 10000.
function planSync(oldIds, newIds) {
  const newSet = new Set(newIds);
  const oldSet = new Set(oldIds);

  const removeOps = [];
  for (let i = oldIds.length - 1; i >= 0; i--) {
    if (!newSet.has(oldIds[i])) removeOps.push({ op: 'remove', index: i });
  }
  const keep = oldIds.filter((id) => newSet.has(id));

  const { insertOps, current } = _planInserts(keep, newIds, oldSet);
  const moveOps = _planMoves(current, newIds);

  return removeOps.concat(insertOps, moveOps);
}

// _fenwickAdd adds delta at 0-indexed position i of a 1-indexed Fenwick tree.
function _fenwickAdd(tree, i, delta) {
  for (let x = i + 1; x < tree.length; x += x & -x) tree[x] += delta;
}

// _fenwickSum returns the inclusive prefix sum through 0-indexed position i.
function _fenwickSum(tree, i) {
  let sum = 0;
  for (let x = i + 1; x > 0; x -= x & -x) sum += tree[x];
  return sum;
}

// _planInserts returns the insert ops for ids in newIds that keep (the
// surviving old ids, in their old relative order) does not have yet, plus
// the resulting array (current) that _planMoves then reorders. Each new id
// is anchored to the keep id it follows in newIds; a Fenwick tree keyed by
// that anchor tracks how many earlier inserts land at or before it, which is
// what an indexOf against a live array would otherwise have to rescan for.
function _planInserts(keep, newIds, oldSet) {
  const gapCount = keep.length + 1;
  const anchorTree = new Array(gapCount + 1).fill(0);
  const buckets = Array.from({ length: gapCount }, () => []);
  const insertOps = [];

  const keepPos = new Map();
  keep.forEach((id, i) => keepPos.set(id, i));

  let currentGap = 0;
  for (const id of newIds) {
    if (oldSet.has(id)) {
      currentGap = keepPos.get(id) + 1;
      continue;
    }

    const index = currentGap + _fenwickSum(anchorTree, currentGap);
    insertOps.push({ op: 'insert', index, id });
    buckets[currentGap].push(id);
    _fenwickAdd(anchorTree, currentGap, 1);
  }

  const current = [];
  for (let g = 0; g < keep.length; g++) {
    current.push(...buckets[g], keep[g]);
  }
  current.push(...buckets[keep.length]);

  return { insertOps, current };
}

// _planMoves returns the move ops that reorder current into newIds, in the
// same "place newPos 0, 1, 2, ..." order the old indexOf-based pass used. A
// Fenwick tree over current's original positions, flagging ids not yet
// placed, gives each id's live index among the untouched remainder in
// O(log n) instead of rescanning the array.
function _planMoves(current, newIds) {
  const origPos = new Map();
  current.forEach((id, i) => origPos.set(id, i));

  const remainingTree = new Array(current.length + 2).fill(0);
  for (let i = 0; i < current.length; i++) _fenwickAdd(remainingTree, i, 1);

  const moveOps = [];
  for (let newPos = 0; newPos < newIds.length; newPos++) {
    const pos = origPos.get(newIds[newPos]);
    const oldPos = newPos + _fenwickSum(remainingTree, pos) - 1;

    if (oldPos !== newPos) moveOps.push({ op: 'move', from: oldPos, to: newPos });
    _fenwickAdd(remainingTree, pos, -1);
  }

  return moveOps;
}

// apply returns a new array after applying ops to ids.
function apply(ids, ops) {
  const result = ids.slice();

  for (const op of ops) {
    if (op.op === 'remove') {
      result.splice(op.index, 1);
    } else if (op.op === 'insert') {
      result.splice(op.index, 0, op.id);
    } else if (op.op === 'move') {
      const item = result.splice(op.from, 1)[0];
      result.splice(op.to, 0, item);
    }
  }

  return result;
}

// indexById returns a Map from id to item, so a caller can look up many
// items by id in O(1) each instead of scanning the list per lookup.
function indexById(list) {
  const result = new Map();
  for (const item of list ?? []) result.set(item.id, item);
  return result;
}

// upsertById returns a new array: replaces the element with the same id,
// or inserts the item if not found, then keeps the array sorted by
// compare. compare is a function(a, b) that returns <0, 0, or >0. Input
// must already be sorted by compare; a binary search finds where item
// belongs so one call never re-sorts the whole array, which would cost
// O(n log n) on every event against a list that barely changed. Does
// not mutate input.
function upsertById(list, item, compare) {
  const index = list.findIndex(el => el.id === item.id);
  const without = index < 0 ? list.slice()
    : list.slice(0, index).concat(list.slice(index + 1));

  const at = _sortedInsertIndex(without, item, compare);
  without.splice(at, 0, item);
  return without;
}

// upsertManyById returns a new array: list with every update in
// updatesById (a Map of id to item, latest entry per id wins) replaced
// or inserted, sorted once by compare. A caller applying K updates
// through upsertById one at a time pays for K separate scans, inserts
// and (when the caller holds the result in a bound property) K
// reassignments of it; this folds a whole batch into one indexing
// pass, one combined sort and one result, for the burst-of-events case
// upsertById's own doc comment above was not written for. Does not
// mutate input.
function upsertManyById(list, updatesById, compare) {
  const byId = indexById(list);
  for (const [id, item] of updatesById) byId.set(id, item);
  return Array.from(byId.values()).sort(compare);
}

// _sortedInsertIndex returns the position in sortedList, already in
// compare order, where item belongs: the first index whose element
// would sort after item.
function _sortedInsertIndex(sortedList, item, compare) {
  let lo = 0;
  let hi = sortedList.length;

  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (compare(sortedList[mid], item) <= 0) lo = mid + 1;
    else hi = mid;
  }

  return lo;
}

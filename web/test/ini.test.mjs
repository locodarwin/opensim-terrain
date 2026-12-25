import assert from 'node:assert/strict';
import test from 'node:test';
import { regionsIn } from '../ini.js';

test('reads regions from Regions.ini', () => {
  const text = '; my regions\r\nx = 1\r\n[Harbour Town]\r\nRegionUUID = 1-2\r\nLocation = "1000, 1001"\r\nSizeX = 512 ; wide\r\nSizeY = 512\r\n\r\n[Small]\r\n;SizeX = 1024\r\nLocation=1002,1000\r\nSizeX = 300\r\n';
  assert.deepEqual(regionsIn(text), [{ name: 'Harbour Town', size: 512, location: [1000, 1001] }, { name: 'Small', size: 256, location: [1002, 1000] }]);
  assert.deepEqual(regionsIn('nothing'), []);
});

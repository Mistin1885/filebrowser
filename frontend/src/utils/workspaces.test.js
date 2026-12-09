import { describe, expect, it, vi } from 'vitest';
vi.mock('@/store/index.ts',()=>({state:{user:{teamSpaces:true,permissions:{admin:false},spaceManager:false}},getters:{},mutations:{}}));
vi.mock('@/utils/url.js',()=>({getApiPath:vi.fn()}));
vi.mock('@/api/utils.ts',()=>({fetchJSON:vi.fn()}));
import { state } from '@/store/index.ts';
import { selectedWorkspace, workspaceSettingVisible } from './workspaces.js';
describe('workspace settings navigation',()=>{
 it('hides user management from ordinary users',()=>{state.user.permissions.admin=false;state.user.spaceManager=false;expect(workspaceSettingVisible({id:'users'})).toBe(false);});
 it('allows managers only the independent workspace page',()=>{state.user.spaceManager=true;expect(workspaceSettingVisible({id:'workspaces'})).toBe(true);expect(workspaceSettingVisible({id:'users'})).toBe(false);expect(workspaceSettingVisible({id:'main'})).toBe(false);expect(workspaceSettingVisible({id:'access'})).toBe(false);expect(workspaceSettingVisible({id:'groups'})).toBe(false);expect(workspaceSettingVisible({id:'systemAdmin'})).toBe(null);});
 it('keeps administrator access and legacy mode behavior',()=>{state.user.permissions.admin=true;expect(workspaceSettingVisible({id:'users'})).toBe(true);state.user.teamSpaces=false;expect(workspaceSettingVisible({id:'workspaces'})).toBe(false);expect(workspaceSettingVisible({id:'groups'})).toBe(null);state.user.teamSpaces=true;});
 it('defaults missing workspace links to the private space',()=>{window.history.replaceState({},'','/files/Files/');expect(selectedWorkspace()).toBe('personal');window.history.replaceState({},'','/files/Files/?workspace=team-3');expect(selectedWorkspace()).toBe('team-3');});
});
describe('storage usage visibility',()=>{
 it('only exposes usage to admins in team-space mode',()=>{
  state.user.teamSpaces=true;state.user.permissions.admin=false;state.user.spaceManager=true;
  expect(workspaceSettingVisible({id:'usage'})).toBe(false);
  state.user.permissions.admin=true;expect(workspaceSettingVisible({id:'usage'})).toBe(true);
  state.user.teamSpaces=false;expect(workspaceSettingVisible({id:'usage'})).toBe(false);
  state.user.teamSpaces=true;
 });
});

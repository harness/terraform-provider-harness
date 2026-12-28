package ansible_inventory

import (
	"context"
	"fmt"

	"github.com/harness/harness-go-sdk/harness/nextgen"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
)

// hostSpec is the state of one host in a manual inventory: the groups that list
// it and its host-level vars. The server keys vars by host, not by group, so a
// host in several groups still has a single set of vars.
type hostSpec struct {
	groups []string
	vars   []nextgen.AnsibleVariable
}

// hostSpecs merges groups.hosts (membership) and the hosts block (vars) into one
// spec per host address. A host that appears only in the hosts block belongs to
// no group.
func hostSpecs(groups, hosts []interface{}) (map[string]hostSpec, error) {
	out := map[string]hostSpec{}
	for gid, g := range manualGroupsByID(groups) {
		for _, addr := range g.hosts {
			spec := out[addr]
			spec.groups = append(spec.groups, gid)
			out[addr] = spec
		}
	}

	declared := make(map[string]bool, len(hosts))
	for _, item := range hosts {
		m := item.(map[string]interface{})
		addr := m["address"].(string)
		if declared[addr] {
			return nil, fmt.Errorf("host %q is declared more than once in hosts", addr)
		}
		declared[addr] = true

		spec := out[addr]
		spec.vars = variablesFromSet(m["vars"])
		out[addr] = spec
	}
	return out, nil
}

// reconcileHosts moves the inventory's hosts from old to desired. Membership and
// vars are both written through create-host, an upsert that replaces whichever
// of groups/vars is sent as a list and keeps whichever is sent as null. Groups
// is only sent when membership changed, because create-host also upserts every
// group it names and resets that group's name to its identifier.
func reconcileHosts(ctx context.Context, c *nextgen.APIClient, s inventoryScope, old, desired map[string]hostSpec) diag.Diagnostics {
	for addr, want := range desired {
		have, existed := old[addr]
		groupsChanged := !existed || !stringSliceSetEqual(have.groups, want.groups)
		varsChanged := !variablesEqual(have.vars, want.vars)
		if !groupsChanged && !varsChanged {
			continue
		}

		body := nextgen.CreateInventoryHostRequest{HostAddress: addr}
		if groupsChanged {
			body.Groups = append([]string{}, want.groups...)
		}
		if varsChanged {
			body.Vars = append([]nextgen.AnsibleVariable{}, want.vars...)
		}
		if httpResp, err := c.AnsibleApi.AnsibleCreateInventoryHost(
			ctx, body, s.account, s.org, s.project, s.invID,
		); err != nil {
			return parseError(fmt.Errorf("set host %s: %w", addr, err), httpResp)
		}
	}

	for addr := range old {
		if _, ok := desired[addr]; ok {
			continue
		}
		if httpResp, err := c.AnsibleApi.AnsibleDeleteInventoryHost(
			ctx, s.org, s.project, s.invID, addr, s.account,
		); err != nil {
			return parseError(fmt.Errorf("delete host %s: %w", addr, err), httpResp)
		}
	}
	return nil
}

// flattenHosts lists every host that has vars, plus every host in no group even
// without vars. A grouped host with no vars is fully described by groups.hosts,
// so leaving it out keeps configs that never use the hosts block diff-free.
func flattenHosts(inv nextgen.ManualInventory) []interface{} {
	grouped := map[string]bool{}
	all := map[string]nextgen.AnsibleHost{}
	for _, g := range inv.Groups {
		for addr, vars := range g.Hosts {
			grouped[addr] = true
			if len(vars) > 0 {
				all[addr] = vars
			}
		}
	}
	for addr, vars := range inv.Hosts {
		if _, ok := all[addr]; !ok || len(vars) > 0 {
			all[addr] = vars
		}
	}

	var out []interface{}
	for addr, vars := range all {
		if len(vars) == 0 && grouped[addr] {
			continue
		}
		out = append(out, map[string]interface{}{
			"address": addr,
			"vars":    flattenVariableMap(vars),
		})
	}
	return out
}

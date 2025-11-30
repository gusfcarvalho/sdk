// Copyright (C) ConfigHub, Inc.
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"

	"github.com/confighub/sdk/cubapi"
	goclientnew "github.com/confighub/sdk/openapi/goclient-new"
	"github.com/spf13/cobra"
)

var organizationUpdateCmd = &cobra.Command{
	Use:   "update <slug or id>",
	Short: "Update a organization",
	Long:  getCommandHelp(`Update a organization.`, ""),
	Args:  cobra.ExactArgs(1),
	RunE:  organizationUpdateCmdRun,
}

func init() {
	addStandardUpdateFlags(organizationUpdateCmd)
	organizationCmd.AddCommand(organizationUpdateCmd)
}

func organizationUpdateCmdRun(cmd *cobra.Command, args []string) error {
	if err := validateStdinFlags(); err != nil {
		return err
	}

	// Validate label removal (organization doesn't support patch mode)
	if err := ValidateLabelRemoval(label, false); err != nil {
		return err
	}
	// Validate delete gate removal (organization doesn't support patch mode)
	if err := ValidateDeleteGateRemoval(deleteGate, false); err != nil {
		return err
	}

	currentOrganization, err := apiGetOrganizationFromSlug(args[0], "*") // get all fields for RMW
	if err != nil {
		return err
	}

	// Capture original state for 3-way merge
	originalOrganization, err := DeepCopy(currentOrganization)
	if err != nil {
		return fmt.Errorf("failed to copy original organization: %w", err)
	}

	// Handle --from-stdin or --filename with optional --replace
	if flagPopulateModelFromStdin || flagFilename != "" {
		existingOrganization := currentOrganization
		if flagReplace {
			// Replace mode - create new entity, allow Version to be overwritten
			currentOrganization = new(goclientnew.Organization)
			currentOrganization.Version = existingOrganization.Version
		}

		if err := populateModelFromFlags(currentOrganization); err != nil {
			return err
		}

		// Ensure essential fields can't be clobbered
		currentOrganization.OrganizationID = existingOrganization.OrganizationID
	}
	err = setLabels(&currentOrganization.Labels)
	if err != nil {
		return err
	}
	err = setDeleteGates(&currentOrganization.DeleteGates)
	if err != nil {
		return err
	}
	ignoredFields := []string{"Version"}

	retryer := OptimisticLockRetryer[*goclientnew.Organization, *goclientnew.UpdateOrganizationResponse]{
		Attempts: retryAttempts,
		Current:  currentOrganization,
		DoUpdate: func(curr *goclientnew.Organization) (*goclientnew.UpdateOrganizationResponse, error) {
			return cubClientNew.UpdateOrganizationWithResponse(ctx, currentOrganization.OrganizationID, *curr)
		},
		IsConflict: func(res *goclientnew.UpdateOrganizationResponse, err error) bool {
			return res.StatusCode() == 409
		},
		GetLatest: func() (*goclientnew.Organization, error) {
			return apiGetOrganizationFromSlug(currentOrganization.OrganizationID.String(), "*")
		},
		IsSuccess: func(res *goclientnew.UpdateOrganizationResponse) bool {
			return res.JSON200 != nil
		},
		GetResult: func(res *goclientnew.UpdateOrganizationResponse) *goclientnew.Organization {
			return res.JSON200
		},
		GetError: func(res *goclientnew.UpdateOrganizationResponse, err error) error {
			return cubapi.InterpretErrorGeneric(err, res)
		},
		LogFunc: func(format string, args ...any) {
			fmt.Fprintf(cmd.OutOrStderr(), format, args...)
		},
		IgnoredFields: ignoredFields,
		Original:      &originalOrganization,
	}

	organizationDetails, err := retryer.UpdateWithRetry()
	if err != nil {
		return err
	}
	displayUpdateResults(organizationDetails, "organization", args[0], organizationDetails.OrganizationID.String(), displayOrganizationDetails)
	return nil
}

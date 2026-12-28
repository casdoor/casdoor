// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

import {Input} from "@/components/ui/input";
import {Switch} from "@/components/ui/switch";
import {EditionNotice} from "@/components/common/EditionNotice";
import {FormRow} from "@/components/crud/FormRow";

/** How the application shows in the workbench portal of its organization. */
export function ApplicationPortalFields({application, updateField}: {application: any; updateField: (key: string, value: any) => void}) {
  return (
    <>
      <FormRow labelKey="application:Portal URL">
        <Input
          value={application.portalUrl ?? ""}
          placeholder={application.homepageUrl || ""}
          onChange={(e) => updateField("portalUrl", e.target.value)}
        />
        {application.portalUrl ? <EditionNotice /> : null}
      </FormRow>
      <FormRow labelKey="application:Hide in portal">
        <Switch checked={!!application.hideInPortal} onCheckedChange={(v) => updateField("hideInPortal", v)} />
        {application.hideInPortal ? <EditionNotice /> : null}
      </FormRow>
    </>
  );
}

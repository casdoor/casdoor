import * as React from "react";
import i18next from "i18next";
import {Link, useLocation, useNavigate, useParams} from "react-router-dom";
import {ShieldCheck, Users} from "lucide-react";
import {UnauthorizedPage} from "@/components/common/UnauthorizedPage";
import {Alert, AlertDescription, AlertTitle} from "@/components/ui/alert";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import {Avatar, AvatarFallback, AvatarImage} from "@/components/ui/avatar";
import {Badge} from "@/components/ui/badge";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {Switch} from "@/components/ui/switch";
import {Popover, PopoverContent, PopoverTrigger} from "@/components/ui/popover";
import {Tabs, TabsContent, TabsList, TabsTrigger} from "@/components/ui/tabs";
import {Tooltip, TooltipContent, TooltipTrigger} from "@/components/ui/tooltip";
import {CountryCodeSelect} from "@/components/common/CountryCodeSelect";
import {ConfirmButton} from "@/components/common/ConfirmButton";
import {Loading} from "@/components/common/Loading";
import {MultiSelect} from "@/components/common/MultiSelect";
import {RegionSelect} from "@/components/common/RegionSelect";
import {SearchableSelect} from "@/components/common/SearchableSelect";
import {EditPageShell} from "@/components/crud/EditPageShell";
import {EditableTable} from "@/components/crud/EditableTable";
import {MapTable} from "@/components/crud/MapTable";
import {formGridClass} from "@/components/crud/FormRow";
import {AffiliationAddressSelect, AffiliationField, useAffiliation} from "@/components/user/AffiliationSelect";
import {CartTable} from "@/components/user/CartTable";
import {CasdoorAppQrCode, CasdoorAppUrl, CasdoorAuthenticatorLink} from "@/components/user/CasdoorAppConnector";
import {ConsentTable} from "@/components/user/ConsentTable";
import {MySessionTable} from "@/components/user/MySessionTable";
import {MyAgentConnections, MyCibaRequests, MyVaultCredentials} from "@/components/agent/MyAgentAccess";
import {FaceIdTable} from "@/components/user/FaceIdTable";
import {CropperDivModal, UserImageField} from "@/components/user/CropperDivModal";
import {ThirdPartyLogins} from "@/components/user/OAuthWidget";
import {AccountItemRow, AccountItemsProvider} from "@/components/user/AccountItemRow";
import {DisableMfaButton} from "@/components/user/DisableMfaButton";
import {EnableMfaButton} from "@/components/user/EnableMfaButton";
import {TotpMfaType} from "@/components/auth/mfa/constants";
import {MfaItemsTable} from "@/components/auth/mfa/MfaItemsTable";
import {isAccountItemVisible} from "@/lib/account-items";
import {PasswordModal} from "@/components/user/PasswordModal";
import {ResetModal} from "@/components/user/ResetModal";
import {PersonalDataActions, RevealButton} from "@/ee/components/user/PersonalInfo";
import {TransactionTable} from "@/components/user/TransactionTable";
import {WebauthnCredentialTable} from "@/components/user/WebauthnCredentialTable";
import {useAccount} from "@/hooks/use-account";
import {useEditRecord} from "@/hooks/use-edit-record";
import {dropExtraPhysicalGroups, useApplicationOptions, useGroupList, useGroupOptions, useOrganizationOptions} from "@/hooks/use-options";
import {getModeTitleKey, submitEdit} from "@/lib/crud";
import * as ApplicationBackend from "@/backend/ApplicationBackend";
import * as OrganizationBackend from "@/backend/OrganizationBackend";
import * as MfaBackend from "@/backend/MfaBackend";
import * as TransactionBackend from "@/backend/TransactionBackend";
import * as UserBackend from "@/backend/UserBackend";
import * as Setting from "@/lib/setting";
import {canDelegated, isDelegatedAdmin, isDelegatedAdminOf} from "@/ee/lib/delegated-admin";

/** the value a Radix tab needs for the account item whose `tab` is the empty string */
const DEFAULT_TAB = "__default__";

const GENDERS = ["Male", "Female", "Other"];
/** the three ID card pictures, stored as user properties and uploaded under the same tag */
const ID_CARD_IMAGES = [
  {field: "idCardFront", uploadKey: "user:Upload ID card front picture", setKey: "user:ID card front"},
  {field: "idCardBack", uploadKey: "user:Upload ID card back picture", setKey: "user:ID card back"},
  {field: "idCardWithPerson", uploadKey: "user:Upload ID card with person picture", setKey: "user:ID card with person"},
];
const ID_CARD_TYPES = ["ID card", "Passport", "Driver license"];
/** the rows of `user.addresses` are object.Address: tag/line1/line2/city/state/zipCode/region */
const ADDRESS_TAGS = [
  {value: "Home", labelKey: "general:Home"},
  {value: "Work", labelKey: "user:Work"},
  {value: "Other", labelKey: "user:Other"},
];

export default function UserEditPage({self}: {self?: boolean} = {}) {
  const params = useParams();
  const navigate = useNavigate();
  const location = useLocation();
  const {account, accessToken, reload: reloadAccount} = useAccount();
  const returnUrl = new URLSearchParams(location.search).get("returnUrl") ?? "";
  // "/account" edits the signed-in user, every other route takes the name from the URL
  const organizationName = self ? account?.owner ?? "" : params.organizationName ?? "";
  const userName = self ? account?.name ?? "" : params.userName ?? "";
  const [saving, setSaving] = React.useState(false);
  // the antd page keeps the open tab in the URL hash; "" is the unnamed tab
  const [activeTab, setActiveTab] = React.useState(() => window.location.hash.replace(/^#/, "") || DEFAULT_TAB);
  const selectTab = (key: string) => {
    setActiveTab(key);
    window.location.hash = key === DEFAULT_TAB ? "" : key;
  };
  const [organization, setOrganization] = React.useState<any>({});
  const [mfaItems, setMfaItems] = React.useState<any[]>([]);
  // the signup application drives the 3rd-party login rows and the reset-code flow
  const [application, setApplication] = React.useState<any>(null);
  // until the user's organization is known, the page cannot tell which rows are hidden
  const [applicationLoaded, setApplicationLoaded] = React.useState(false);
  const [transactions, setTransactions] = React.useState<any[]>([]);

  const organizations = useOrganizationOptions();
  const applications = useApplicationOptions(organizationName);
  const groups = useGroupOptions(organizationName);
  const groupList = useGroupList(organizationName);

  const {record: user, updateField, updateFields, loading, denied, mode, setMode, reload} = useEditRecord<any>({
    // the account items can hide the organization and name from the user, but the page
    // still needs them to recognize the signed-in user and to save to the right user
    fetch: () => UserBackend.getUser(organizationName, userName).then((res: any) => {
      if (res.status === "ok" && res.data) {
        res.data = {...res.data, owner: res.data.owner || organizationName, name: res.data.name || userName};
      }
      return res;
    }),
    deps: [organizationName, userName],
  });
  const affiliation = useAffiliation(application, user);
  // users in built-in are global admins, so the server refuses new ones until the
  // organization allows it; say so before the form is filled in, not after saving
  const [builtInOrganization, setBuiltInOrganization] = React.useState<any>(null);
  const addingToBuiltIn = mode === "add" && user?.owner === "built-in";
  React.useEffect(() => {
    if (!addingToBuiltIn) {
      return;
    }
    OrganizationBackend.getOrganization("admin", "built-in").then((res: any) => {
      if (res.status === "ok" && res.data) {
        setBuiltInOrganization(res.data);
      }
    });
  }, [addingToBuiltIn]);

  const allowBuiltInUsers = async() => {
    const res: any = await OrganizationBackend.updateOrganization("admin", "built-in", {
      ...builtInOrganization,
      hasPrivilegeConsent: true,
    });
    if (res.status === "ok") {
      setBuiltInOrganization({...builtInOrganization, hasPrivilegeConsent: true});
      Setting.showMessage("success", i18next.t("general:Successfully saved"));
    } else {
      Setting.showMessage("error", res.msg);
    }
  };

  React.useEffect(() => {
    setMfaItems(user?.multiFactorAuths ?? []);
  }, [user]);

  // the ID verification provider an admin has to finish: {provider, integrationId, installed, cause}
  const [idvSetup, setIdvSetup] = React.useState<any>(null);
  const [verifying, setVerifying] = React.useState(false);
  const requestVerification = (target: any) => {
    setVerifying(true);
    // a check on the service's own page, such as photographing a passport, comes back here
    const back = `${window.location.origin}${location.pathname}?idv=return${window.location.hash}`;
    UserBackend.verifyIdentification(target.owner, target.name, "", back).then((res: any) => {
      if (res.status === "ok") {
        if (res.data2?.status === "redirect" && res.data2.redirectUrl) {
          window.location.href = res.data2.redirectUrl;
        } else if (res.data2?.status === "pending") {
          Setting.showMessage("info", i18next.t("user:The verification is still being processed, try again later"));
        } else {
          Setting.showMessage("success", i18next.t("user:Identity verification successful"));
          reload();
        }
      } else if (res.code === "idv-unavailable" && res.data?.provider) {
        setIdvSetup(res.data);
      } else {
        Setting.showMessage("error", res.msg);
      }
    }).finally(() => setVerifying(false));
  };
  const idvReturnHandled = React.useRef(false);
  React.useEffect(() => {
    if (idvReturnHandled.current || !user?.name || mode === "add") {
      return;
    }
    const params = new URLSearchParams(location.search);
    if (params.get("idv") !== "return") {
      return;
    }
    idvReturnHandled.current = true;
    params.delete("idv");
    navigate({pathname: location.pathname, search: params.toString()}, {replace: true});
    requestVerification(user);
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [user?.name, mode]);

  React.useEffect(() => {
    OrganizationBackend.getOrganization("admin", organizationName).then((res: any) => {
      if (res.status === "ok") {
        setOrganization(res.data ?? {});
      }
    });
  }, [organizationName]);

  React.useEffect(() => {
    // in "add" mode the user is not persisted yet, so both requests would fail
    if (mode === "add" || !organizationName || !userName) {
      return;
    }
    setApplicationLoaded(false);
    ApplicationBackend.getUserApplication(organizationName, userName)
      .then((res: any) => {
        if (res.status === "ok") {
          setApplication(res.data ?? null);
        }
      })
      .finally(() => setApplicationLoaded(true));
    TransactionBackend.getTransactions(organizationName, "", "", "user", userName).then((res: any) => {
      if (res.status === "ok") {
        setTransactions(res.data ?? []);
      }
    });
  }, [mode, organizationName, userName]);

  React.useEffect(() => {
    // in "add" mode the user has no application yet, so the accountItems layout is
    // resolved from the signup application the new user will belong to
    if (mode !== "add" || !user?.signupApplication) {
      return;
    }
    ApplicationBackend.getApplication("admin", user.signupApplication).then((res: any) => {
      if (res.status === "ok") {
        setApplication(res.data ?? null);
      }
    });
  }, [mode, user?.signupApplication]);

  if (denied) {
    return <UnauthorizedPage />;
  }

  if (loading || user === null || (self && !account) || (mode !== "add" && !applicationLoaded)) {
    return <Loading />;
  }

  const isSelf = Setting.isSelfUser(account, user);
  const isLocalAdmin = Setting.isLocalAdminUser(account);
  // a delegated admin edits the users of their groups like an admin, except making admins and renaming
  const isDelegated = !isLocalAdmin && !isSelf && isDelegatedAdmin(account) && (mode === "add" || isDelegatedAdminOf(account, user));
  const isAdmin = isLocalAdmin || isDelegated;
  // The form layout and MFA items are a per-organization policy, and `get-user-application`
  // is the only way a non-admin can read their own organization, so prefer it over the
  // admin-only `get-organization` this page also fetches.
  const userOrganization = application?.organizationObj ?? organization;
  // only offer the methods in the MFA items, an enabled one stays so it can still be edited or disabled
  const allowedMfaTypes = Setting.getAllowedMfaTypes(user, userOrganization);
  const visibleMfaItems = mfaItems.filter(
    (item: any) => item.enabled || allowedMfaTypes.length === 0 || allowedMfaTypes.includes(item.mfaType),
  );

  const save = async(exitAfterSave: boolean) => {
    const isAdd = mode === "add";
    setSaving(true);
    await submitEdit({
      mode,
      record: Setting.deepCopy(user),
      add: (record) => UserBackend.addUser(record),
      update: (record) => UserBackend.updateUser(organizationName, userName, record),
      onSaved: () => {
        setMode("edit");
        if (isSelf) {
          reloadAccount();
        }
        if (exitAfterSave) {
          // Casdoor can send a user here to complete their profile and hand them
          // back afterwards; without that the user list is admin-only, so a plain
          // user goes home instead.
          if (returnUrl) {
            Setting.goToLink(returnUrl);
          } else if (self || !isAdmin) {
            navigate("/");
          } else {
            navigate("/users");
          }
        } else if (user.name !== userName) {
          navigate(`/users/${user.owner}/${user.name}`, {replace: true});
        } else if (isAdd) {
          // the user exists now: its ID is generated by the server, and its avatar,
          // MFA and consents can be loaded
          reload();
        }
      },
      onFailed: () => {
        // a rejected rename would otherwise leave the form pointing at a user that
        // does not exist, and the next save would hit the wrong URL
        if (!isAdd) {
          updateFields({owner: organizationName, name: userName});
        }
      },
    });
    setSaving(false);
  };

  const setPreferredMfa = (mfaType: string) => {
    MfaBackend.SetPreferredMfa({owner: user.owner, name: user.name, mfaType}).then((res: any) => {
      if (res.status === "ok") {
        setMfaItems(res.data ?? []);
      } else {
        Setting.showMessage("error", res.msg);
      }
    });
  };

  const verifyIdentification = () => {
    if (!user.idCard || !user.idCardType) {
      Setting.showMessage("error", i18next.t("user:Please fill in ID card information first"));
      return;
    }
    if (!user.realName) {
      Setting.showMessage("error", i18next.t("user:Please fill in your real name first"));
      return;
    }
    // the backend picks the provider, and installs one from the Marketplace if the organization has none
    requestVerification(user);
  };

  const isSelfOrAdmin = isSelf || isAdmin;

  const avatarUrl = Setting.getEffectiveAvatarUrl(user);

  const extraInputs: Record<string, React.ReactNode> = {
    "Deleted time": <Input value={Setting.getFormattedDate(user.deletedTime) ?? ""} disabled />,
    "Last signin time": <Input value={Setting.getFormattedDate(user.lastSigninTime) ?? ""} disabled />,
    "Last signin IP": <Input value={user.lastSigninIp ?? ""} disabled />,
  };

  const rows: Record<string, React.ReactNode> = {
    "Organization": (
      <AccountItemRow name="Organization" labelKey="general:Organization">
        <SearchableSelect
          value={user.owner}
          disabled={!Setting.isAdminUser(account)}
          onChange={(v) => updateField("owner", v)}
          options={organizations}
        />
      </AccountItemRow>
    ),
    "ID": (
      <AccountItemRow name="ID" labelKey="general:ID">
        <Input value={user.id ?? ""} onChange={(e) => updateField("id", e.target.value)} />
      </AccountItemRow>
    ),
    "Name": (
      <AccountItemRow name="Name" labelKey="general:Name">
        <Input value={user.name ?? ""} disabled={!isLocalAdmin && !(isDelegated && mode === "add")} onChange={(e) => updateField("name", e.target.value)} />
      </AccountItemRow>
    ),
    "Display name": (
      <AccountItemRow name="Display name" labelKey="general:Display name">
        <Input value={user.displayName ?? ""} onChange={(e) => updateField("displayName", e.target.value)} />
      </AccountItemRow>
    ),
    "First name": (
      <AccountItemRow name="First name" labelKey="general:First name">
        <Input value={user.firstName ?? ""} onChange={(e) => updateField("firstName", e.target.value)} />
      </AccountItemRow>
    ),
    "Last name": (
      <AccountItemRow name="Last name" labelKey="general:Last name">
        <Input value={user.lastName ?? ""} onChange={(e) => updateField("lastName", e.target.value)} />
      </AccountItemRow>
    ),
    "Avatar": (
      <AccountItemRow name="Avatar" labelKey="general:Avatar">
        <div className="flex items-center gap-3">
          <Avatar className="h-16 w-16">
            {avatarUrl ? <AvatarImage src={avatarUrl} alt={user.name} /> : null}
            <AvatarFallback style={{backgroundColor: Setting.getAvatarColor(user.name ?? "?"), color: "#fff"}}>
              {(user.name || "?").charAt(0).toUpperCase()}
            </AvatarFallback>
          </Avatar>
          <Input value={user.avatar ?? ""} onChange={(e) => updateField("avatar", e.target.value)} />
          {/* the upload creates a resource owned by the user, so it needs the user to exist */}
          {mode === "add" ? null : (
            <CropperDivModal
              tag="avatar"
              title={i18next.t("user:Upload a photo")}
              setTitle={i18next.t("user:Set new profile picture")}
              buttonText={`${i18next.t("user:Upload a photo")}...`}
              user={user}
              organization={userOrganization}
              onUploaded={reload}
            />
          )}
        </div>
      </AccountItemRow>
    ),
    "Email": (
      <AccountItemRow name="Email" labelKey="general:Email">
        <div className="flex items-center gap-2">
          <Input type="email" value={user.email ?? ""} disabled={!isAdmin} onChange={(e) => updateField("email", e.target.value)} />
          {!isSelf ? <RevealButton userId={`${user.owner}/${user.name}`} field="email" value={user.email} onReveal={(v) => updateField("email", v)} /> : null}
          {isAdmin ? (
            <label className="flex shrink-0 items-center gap-2 text-sm">
              <Switch checked={!!user.emailVerified} onCheckedChange={(v) => updateField("emailVerified", v)} />
              {i18next.t("user:Verified")}
            </label>
          ) : user.emailVerified ? (
            <Badge variant="success">{i18next.t("user:Verified")}</Badge>
          ) : null}
          {/* the backend resolves the current user itself, so only the user can reset their own */}
          {isSelf ? (
            <ResetModal application={application} destType="email" buttonText={i18next.t("user:Reset Email...")} />
          ) : null}
        </div>
      </AccountItemRow>
    ),
    "Phone": (
      <AccountItemRow name="Phone" labelKey="general:Phone">
        <div className="flex gap-2">
          <div className="w-32 shrink-0">
            <CountryCodeSelect
              value={user.countryCode ?? ""}
              onChange={(v) => updateField("countryCode", v)}
              countryCodes={userOrganization.countryCodes}
            />
          </div>
          <Input value={user.phone ?? ""} disabled={!isAdmin} onChange={(e) => updateField("phone", e.target.value)} />
          {!isSelf ? <RevealButton userId={`${user.owner}/${user.name}`} field="phone" value={user.phone} onReveal={(v) => updateField("phone", v)} /> : null}
          {isSelf ? (
            <ResetModal
              application={application}
              destType="phone"
              countryCode={user.countryCode ?? ""}
              buttonText={i18next.t("user:Reset Phone...")}
            />
          ) : null}
        </div>
      </AccountItemRow>
    ),
    "User type": (
      <AccountItemRow name="User type" labelKey="general:User type">
        <SearchableSelect
          value={user.type || "normal-user"}
          onChange={(v) => updateField("type", v)}
          options={(userOrganization.userTypes?.length > 0
            ? userOrganization.userTypes
            : ["normal-user", "paid-user"]
          ).map((item: string) => ({value: item, label: item}))}
        />
      </AccountItemRow>
    ),
    "Tag": (
      <AccountItemRow name="Tag" labelKey="general:Tag">
        {/* an organization that lists its tags picks from them; the second
              token of "<name>|<zh name>" is the label shown in Chinese */}
        {(userOrganization?.tags?.length ?? 0) > 0 ? (
          <SearchableSelect
            value={user.tag ?? ""}
            onChange={(v) => updateField("tag", v)}
            options={(userOrganization.tags as string[]).map((tag) => {
              const tokens = tag.split("|");
              return {value: tokens[0], label: Setting.getLanguage() !== "zh" ? tokens[0] : tokens[1]};
            })}
          />
        ) : (
          <Input value={user.tag ?? ""} onChange={(e) => updateField("tag", e.target.value)} />
        )}
      </AccountItemRow>
    ),
    "Signup application": (
      <AccountItemRow name="Signup application" labelKey="general:Signup application">
        <SearchableSelect
          value={user.signupApplication ?? ""}
          onChange={(v) => updateField("signupApplication", v)}
          options={applications}
        />
      </AccountItemRow>
    ),
    "Groups": (
      <AccountItemRow name="Groups" labelKey="general:Groups">
        <MultiSelect
          value={user.groups ?? []}
          onChange={(v) => {
            // a user belongs to at most one Physical group
            if (dropExtraPhysicalGroups(v, groupList)) {
              Setting.showMessage("error", i18next.t("general:You can only select one physical group"));
              return;
            }
            updateField("groups", v);
          }}
          options={groups}
        />
      </AccountItemRow>

    ),
    "Country/Region": (
      <AccountItemRow name="Country/Region" labelKey="user:Country/Region">
        <RegionSelect value={user.region ?? ""} onChange={(v) => updateField("region", v)} />
      </AccountItemRow>
    ),
    "Location": (
      <AccountItemRow name="Location" labelKey="user:Location">
        <Input value={user.location ?? ""} onChange={(e) => updateField("location", e.target.value)} />
      </AccountItemRow>
    ),
    "Address": (
      <AccountItemRow name="Address" labelKey="user:Address">
        {affiliation.enabled ? (
          <AffiliationAddressSelect
            value={user.address}
            options={affiliation.addressOptions}
            onChange={(value) => {
              // a new address invalidates the affiliation picked under the old one
              updateFields({address: value, affiliation: "", score: 0});
              affiliation.loadAffiliationOptions(value);
            }}
          />
        ) : (
        // antd edits the two lines of `address` as their own inputs
          <div className="space-y-2">
            {[0, 1].map((line) => (
              <div key={line} className="flex items-center gap-2">
                <span className="w-28 shrink-0 text-sm text-muted-foreground">
                  {`${i18next.t("user:Address line")} ${line + 1}`}
                </span>
                <Input
                  value={user.address?.[line] ?? ""}
                  onChange={(e) => {
                    const next = [...(user.address ?? [])];
                    next[line] = e.target.value;
                    updateField("address", next);
                  }}
                />
              </div>
            ))}
          </div>
        )}
      </AccountItemRow>
    ),
    "Addresses": (
      <AccountItemRow name="Addresses" labelKey="user:Addresses" block>
        <EditableTable
          rows={user.addresses ?? []}
          onChange={(rows) => updateField("addresses", rows)}
          newRow={() => ({tag: "", line1: "", line2: "", city: "", state: "", zipCode: "", region: ""})}
          columns={[
            {
              key: "tag",
              title: i18next.t("general:Tag"),
              width: 130,
              render: (row: any, _i, patch) => (
                <SearchableSelect
                  value={row.tag ?? ""}
                  onChange={(v) => patch({tag: v})}
                  options={ADDRESS_TAGS.map((item) => ({value: item.value, label: i18next.t(item.labelKey)}))}
                />
              ),
            },
            {
              key: "line1",
              title: i18next.t("user:Line 1"),
              width: 160,
              render: (row: any, _i, patch) => (
                <Input value={row.line1 ?? ""} onChange={(e) => patch({line1: e.target.value})} />
              ),
            },
            {
              key: "line2",
              title: i18next.t("user:Line 2"),
              width: 160,
              render: (row: any, _i, patch) => (
                <Input value={row.line2 ?? ""} onChange={(e) => patch({line2: e.target.value})} />
              ),
            },
            {
              key: "city",
              title: i18next.t("user:City"),
              width: 130,
              render: (row: any, _i, patch) => (
                <Input value={row.city ?? ""} onChange={(e) => patch({city: e.target.value})} />
              ),
            },
            {
              key: "state",
              title: i18next.t("general:State"),
              width: 120,
              render: (row: any, _i, patch) => (
                <Input value={row.state ?? ""} onChange={(e) => patch({state: e.target.value})} />
              ),
            },
            {
              key: "zipCode",
              title: i18next.t("user:Zip code"),
              width: 120,
              render: (row: any, _i, patch) => (
                <Input value={row.zipCode ?? ""} onChange={(e) => patch({zipCode: e.target.value})} />
              ),
            },
            {
              key: "region",
              title: i18next.t("provider:Region"),
              width: 170,
              render: (row: any, _i, patch) => (
                <RegionSelect value={row.region ?? ""} onChange={(v) => patch({region: v})} />
              ),
            },
          ]}
        />
      </AccountItemRow>
    ),
    "Affiliation": (
      <AccountItemRow name="Affiliation" labelKey="user:Affiliation">
        <AffiliationField
          enabled={affiliation.enabled}
          value={user.affiliation}
          options={affiliation.affiliationOptions}
          onChange={(name, score) =>
            score === undefined ? updateField("affiliation", name) : updateFields({affiliation: name, score})
          }
        />
      </AccountItemRow>
    ),
    "Title": (
      <AccountItemRow name="Title" labelKey="general:Title">
        <Input value={user.title ?? ""} onChange={(e) => updateField("title", e.target.value)} />
      </AccountItemRow>
    ),
    "Homepage": (
      <AccountItemRow name="Homepage" labelKey="user:Homepage">
        <Input value={user.homepage ?? ""} onChange={(e) => updateField("homepage", e.target.value)} />
      </AccountItemRow>
    ),
    "Bio": (
      <AccountItemRow name="Bio" labelKey="user:Bio">
        <Input value={user.bio ?? ""} onChange={(e) => updateField("bio", e.target.value)} />
      </AccountItemRow>
    ),
    "Gender": (
      <AccountItemRow name="Gender" labelKey="user:Gender">
        <SearchableSelect
          value={user.gender ?? ""}
          onChange={(v) => updateField("gender", v)}
          options={GENDERS.map((item) => ({value: item, label: item}))}
        />
      </AccountItemRow>
    ),
    "Birthday": (
      <AccountItemRow name="Birthday" labelKey="user:Birthday">
        <Input value={user.birthday ?? ""} onChange={(e) => updateField("birthday", e.target.value)} />
      </AccountItemRow>
    ),
    "Education": (
      <AccountItemRow name="Education" labelKey="user:Education">
        <Input value={user.education ?? ""} onChange={(e) => updateField("education", e.target.value)} />
      </AccountItemRow>
    ),
    "ID card type": (
      <AccountItemRow name="ID card type" labelKey="user:ID card type">
        <SearchableSelect
          value={user.idCardType ?? ""}
          onChange={(v) => updateField("idCardType", v)}
          options={ID_CARD_TYPES.map((item) => ({value: item, label: item}))}
        />
      </AccountItemRow>
    ),
    "ID card": (
      <AccountItemRow name="ID card" labelKey="user:ID card">
        <div className="flex items-center gap-2">
          <Input value={user.idCard ?? ""} onChange={(e) => updateField("idCard", e.target.value)} />
          {!isSelf ? <RevealButton userId={`${user.owner}/${user.name}`} field="idCard" value={user.idCard} onReveal={(v) => updateField("idCard", v)} /> : null}
        </div>
      </AccountItemRow>
    ),
    "Real name": (
      <AccountItemRow name="Real name" labelKey="application:Real name">
        <Input
          value={user.realName ?? ""}
          placeholder={i18next.t("user:Please enter your real name")}
          onChange={(e) => updateField("realName", e.target.value)}
        />
      </AccountItemRow>
    ),
    "ID card info": (
      <AccountItemRow name="ID card info" labelKey="user:ID card info" block>
        <div className="flex flex-wrap gap-4">
          {ID_CARD_IMAGES.map((entry) => (
            <UserImageField
              key={entry.field}
              imageUrl={user.properties?.[entry.field] ?? ""}
              title={i18next.t(entry.uploadKey)}
              setTitle={i18next.t(entry.setKey)}
              tag={entry.field}
              user={user}
              organization={userOrganization}
              canUpload={mode !== "add"}
              onUploaded={reload}
            />
          ))}
        </div>
      </AccountItemRow>
    ),
    "ID verification": (
      <AccountItemRow name="ID verification" labelKey="user:ID verification">
        <div className="flex items-center gap-2">
          <Button
            // the verification result is written back to the saved user, so it needs the user to exist
            disabled={!!user.isVerified || mode === "add" || verifying}
            onClick={verifyIdentification}
          >
            {user.isVerified ? i18next.t("user:Verified") : i18next.t("user:Verify Identity")}
          </Button>
          {isAdmin ? (
            <Switch checked={!!user.isVerified} onCheckedChange={(v) => updateField("isVerified", v)} />
          ) : user.isVerified ? (
            <Badge variant="success">{i18next.t("user:Identity verified")}</Badge>
          ) : null}
          <AlertDialog open={!!idvSetup} onOpenChange={(open) => !open && setIdvSetup(null)}>
            <AlertDialogContent>
              <AlertDialogHeader>
                <AlertDialogTitle>{i18next.t("user:Set up ID verification")}</AlertDialogTitle>
                <AlertDialogDescription>
                  {idvSetup?.installed
                    ? i18next.t("user:Casdoor installed the plugin %s from the Marketplace for ID verification, fill in its keys and users can verify").replace("%s", idvSetup.integrationId)
                    : i18next.t("user:The ID verification provider %s does not work").replace("%s", idvSetup?.provider ?? "")}
                </AlertDialogDescription>
                {!idvSetup?.installed && idvSetup?.cause ? (
                  <p className="break-all rounded-md bg-muted px-3 py-2 font-mono text-xs text-muted-foreground">{idvSetup.cause}</p>
                ) : null}
              </AlertDialogHeader>
              <AlertDialogFooter>
                <AlertDialogCancel>{i18next.t("general:Cancel")}</AlertDialogCancel>
                <AlertDialogAction onClick={() => navigate(`/providers/${idvSetup.provider}`)}>{i18next.t("user:Fill in the keys")}</AlertDialogAction>
              </AlertDialogFooter>
            </AlertDialogContent>
          </AlertDialog>
        </div>
      </AccountItemRow>
    ),
    "Language": (
      <AccountItemRow name="Language" labelKey="user:Language">
        <Input value={user.language ?? ""} onChange={(e) => updateField("language", e.target.value)} />
      </AccountItemRow>
    ),
    "Score": (
      <AccountItemRow name="Score" labelKey="user:Score">
        <Input
          type="number"
          value={user.score ?? 0}
          onChange={(e) => updateField("score", Setting.myParseInt(e.target.value))}
        />
      </AccountItemRow>
    ),
    "UID number": (
      <AccountItemRow name="UID number" labelKey="general:UID number">
        <Input
          type="number"
          min={0}
          step={1}
          value={user.uidNumber ?? 0}
          onChange={(e) => updateField("uidNumber", Setting.myParseInt(e.target.value))}
        />
      </AccountItemRow>
    ),
    "Ranking": (
      <AccountItemRow name="Ranking" labelKey="user:Ranking">
        <Input
          type="number"
          value={user.ranking ?? 0}
          onChange={(e) => updateField("ranking", Setting.myParseInt(e.target.value))}
        />
      </AccountItemRow>
    ),
    "Karma": (
      <AccountItemRow name="Karma" labelKey="user:Karma">
        <Input
          type="number"
          value={user.karma ?? 0}
          onChange={(e) => updateField("karma", Setting.myParseInt(e.target.value))}
        />
      </AccountItemRow>
    ),
    "Balance credit": (
      <AccountItemRow name="Balance credit" labelKey="organization:Balance credit">
        <Input
          type="number"
          step="0.01"
          value={user.balanceCredit ?? 0}
          onChange={(e) => updateField("balanceCredit", Number(e.target.value))}
        />
      </AccountItemRow>
    ),
    "Properties": (
      <AccountItemRow name="Properties" labelKey="user:Properties" block>
        <MapTable
          value={user.properties}
          onChange={(value) => updateField("properties", value)}
          keyTitle={i18next.t("general:Name")}
          valueTitle={i18next.t("webhook:Value")}
          keyWidth={240}
        />
      </AccountItemRow>
    ),
    "Balance": (
      <AccountItemRow name="Balance" labelKey="user:Balance">
        <Input
          type="number"
          step="0.01"
          value={user.balance ?? 0}
          onChange={(e) => updateField("balance", Number(e.target.value))}
        />
      </AccountItemRow>
    ),
    "Balance currency": (
      <AccountItemRow name="Balance currency" labelKey="organization:Balance currency">
        <SearchableSelect
          value={user.balanceCurrency || "USD"}
          onChange={(v) => updateField("balanceCurrency", v)}
          options={(Setting.CurrencyOptions as any[]).map((item) => ({
            value: item.id,
            label: Setting.getCurrencyWithFlag(item.id),
          }))}
        />
      </AccountItemRow>
    ),
    "Cart": (
      <AccountItemRow name="Cart" labelKey="general:Cart" block>
        <CartTable cart={user.cart ?? []} />
      </AccountItemRow>
    ),
    "Transactions": (
      <AccountItemRow name="Transactions" labelKey="general:Transactions" block>
        <TransactionTable transactions={transactions} />
      </AccountItemRow>

    ),
    "Password": (
      <AccountItemRow name="Password" labelKey="general:Password">
        {/* set-password needs an existing user, so in "add" mode the initial
            password is edited directly on the user to be created */}
        {mode === "add" ? (
          <Input
            type="password"
            autoComplete="new-password"
            value={user.password ?? ""}
            placeholder={i18next.t("user:New Password")}
            onChange={(e) => updateField("password", e.target.value)}
          />
        ) : user.name !== userName ? (
          <Tooltip>
            <TooltipTrigger asChild>
              <span className="inline-block">
                <PasswordModal
                  user={user}
                  userName={userName}
                  organization={userOrganization}
                  account={account}
                  disabled={true}
                />
              </span>
            </TooltipTrigger>
            <TooltipContent>
              {i18next.t("user:You have changed the username, please save your change first before modifying the password")}
            </TooltipContent>
          </Tooltip>
        ) : (
          <PasswordModal
            user={user}
            userName={userName}
            organization={userOrganization}
            account={account}
            disabled={(!isAdmin && !isSelf) || (isDelegated && !canDelegated(account, "passwords"))}
            onPasswordUpdated={() => updateField("needUpdatePassword", false)}
          />
        )}
      </AccountItemRow>
    ),
    "Need update password": (
      <AccountItemRow name="Need update password" labelKey="user:Need update password">
        <Switch
          checked={!!user.needUpdatePassword}
          onCheckedChange={(v) => updateField("needUpdatePassword", v)}
        />
      </AccountItemRow>
    ),
    "Is admin": (
      <AccountItemRow name="Is admin" labelKey="user:Is admin">
        <Switch
          checked={!!user.isAdmin}
          disabled={!isLocalAdmin}
          onCheckedChange={(v) => updateField("isAdmin", v)}
        />
      </AccountItemRow>
    ),
    "Is forbidden": (
      <AccountItemRow name="Is forbidden" labelKey="user:Is forbidden">
        <Switch
          checked={!!user.isForbidden}
          disabled={!isAdmin}
          onCheckedChange={(v) => updateField("isForbidden", v)}
        />
        {user.pendingApproval ? (
          <p className="mt-1 text-xs text-muted-foreground">{i18next.t("user:Waiting for approval, turn it off to approve the user")}</p>
        ) : null}
      </AccountItemRow>
    ),
    "Is deleted": (
      <AccountItemRow name="Is deleted" labelKey="user:Is deleted">
        <Switch
          checked={!!user.isDeleted}
          disabled={!isAdmin}
          onCheckedChange={(v) => updateField("isDeleted", v)}
        />
      </AccountItemRow>
    ),
    "IP whitelist": (
      <AccountItemRow name="IP whitelist" labelKey="general:IP whitelist">
        <Input
          value={user.ipWhitelist ?? ""}
          onChange={(e) => updateField("ipWhitelist", e.target.value)}
        />
      </AccountItemRow>
    ),
    "MFA items": (
      <AccountItemRow name="MFA items" labelKey="general:MFA items" block>
        <MfaItemsTable rows={user.mfaItems} onChange={(rows) => updateField("mfaItems", rows)} />
      </AccountItemRow>
    ),
    "Managed accounts": (
      <AccountItemRow name="Managed accounts" labelKey="user:Managed accounts" block>
        <EditableTable
          rows={user.managedAccounts ?? []}
          onChange={(rows) => updateField("managedAccounts", rows)}
          newRow={() => ({application: "", username: "", password: "", signinUrl: ""})}
          reorderable={false}
          columns={[
            {
              key: "application",
              title: i18next.t("general:Application"),
              width: 200,
              render: (row: any, _i, patch) => (
                <SearchableSelect
                  value={row.application}
                  onChange={(v) => patch({application: v})}
                  options={applications}
                />
              ),
            },
            {
              key: "username",
              title: i18next.t("signup:Username"),
              width: 180,
              render: (row: any, _i, patch) => (
                <Input value={row.username ?? ""} onChange={(e) => patch({username: e.target.value})} />
              ),
            },
            {
              key: "password",
              title: i18next.t("general:Password"),
              width: 180,
              render: (row: any, _i, patch) => (
                // a saved password comes back as "***" and stays as it is until a new one is typed
                <Input
                  type="password"
                  autoComplete="new-password"
                  value={row.password === "***" ? "" : row.password ?? ""}
                  placeholder={row.password === "***" ? i18next.t("user:Saved, type to change") : ""}
                  onChange={(e) => patch({password: e.target.value === "" && row.password === "***" ? "***" : e.target.value})}
                />
              ),
            },
            {
              key: "signinUrl",
              title: i18next.t("general:Signin URL"),
              render: (row: any, _i, patch) => (
                <Input value={row.signinUrl ?? ""} onChange={(e) => patch({signinUrl: e.target.value})} />
              ),
            },
          ]}
        />
      </AccountItemRow>
    ),
    "MFA accounts": (
      <AccountItemRow name="MFA accounts" labelKey="user:MFA accounts" block>
        <div className="space-y-2">
          {/* the Casdoor Authenticator app takes these over by scanning the QR / opening the link */}
          <p className="text-sm text-muted-foreground">
            {i18next.t("user:Scan the QR code with Casdoor Authenticator to sync these MFA accounts to your phone")}
          </p>
          <CasdoorAuthenticatorLink />
          <div className="flex flex-wrap gap-2">
            <Popover>
              <PopoverTrigger asChild>
                <Button variant="outline" size="sm">{i18next.t("general:QR Code")}</Button>
              </PopoverTrigger>
              <PopoverContent className="w-auto">
                <CasdoorAppQrCode accessToken={accessToken ?? undefined} icon={user.avatar} />
              </PopoverContent>
            </Popover>
            <Popover>
              <PopoverTrigger asChild>
                <Button variant="outline" size="sm">{i18next.t("general:URL")}</Button>
              </PopoverTrigger>
              <PopoverContent className="w-96">
                <CasdoorAppUrl accessToken={accessToken ?? undefined} />
              </PopoverContent>
            </Popover>
          </div>
          <EditableTable
            rows={user.mfaAccounts ?? []}
            onChange={(rows) => updateField("mfaAccounts", rows)}
            newRow={() => ({accountName: "", issuer: "", secretKey: "", origin: ""})}
            columns={[
              {
                key: "accountName",
                title: i18next.t("cert:Account"),
                width: 180,
                render: (row: any, _i, patch) => (
                  <Input value={row.accountName ?? ""} onChange={(e) => patch({accountName: e.target.value})} />
                ),
              },
              {
                key: "issuer",
                title: "Issuer",
                width: 180,
                render: (row: any, _i, patch) => (
                  <Input value={row.issuer ?? ""} onChange={(e) => patch({issuer: e.target.value})} />
                ),
              },
              {
                key: "origin",
                title: i18next.t("general:URL"),
                width: 180,
                render: (row: any, _i, patch) => (
                  <Input value={row.origin ?? ""} onChange={(e) => patch({origin: e.target.value})} />
                ),
              },
              {
                key: "secretKey",
                title: i18next.t("provider:Secret key"),
                render: (row: any, _i, patch) => (
                  <Input
                    type="password"
                    value={row.secretKey ?? ""}
                    onChange={(e) => patch({secretKey: e.target.value})}
                  />
                ),
              },
              {
                key: "logo",
                title: i18next.t("general:Logo"),
                width: 70,
                render: (row: any) => <IssuerLogo issuer={row.issuer} />,
              },
            ]}
          />
        </div>
      </AccountItemRow>
    ),
    "WebAuthn credentials": (
      <AccountItemRow name="WebAuthn credentials" labelKey="user:WebAuthn credentials" block>
        <WebauthnCredentialTable
          table={user.webauthnCredentials ?? []}
          isSelf={isSelf}
          onUpdateTable={(rows) => updateField("webauthnCredentials", rows)}
          refresh={reload}
        />
      </AccountItemRow>
    ),
    "Face ID": (
      <AccountItemRow name="Face ID" labelKey="user:Face IDs" block>
        <FaceIdTable
          table={user.faceIds ?? []}
          account={account}
          onUpdateTable={(rows) => updateField("faceIds", rows)}
        />
      </AccountItemRow>
    ),
    "Last change password time": (
      <AccountItemRow name="Last change password time" labelKey="user:Last change password time">
        <Input value={Setting.getFormattedDate(user.lastChangePasswordTime) ?? ""} disabled />
      </AccountItemRow>
    ),
    "Deleted time": (
      <AccountItemRow name="Deleted time" labelKey="user:Deleted time">
        {extraInputs["Deleted time"]}
      </AccountItemRow>
    ),
    "Last signin time": (
      <AccountItemRow name="Last signin time" labelKey="user:Last signin time">
        {extraInputs["Last signin time"]}
      </AccountItemRow>
    ),
    "Last signin IP": (
      <AccountItemRow name="Last signin IP" labelKey="user:Last signin IP">
        {extraInputs["Last signin IP"]}
      </AccountItemRow>
    ),
    "Multi-factor authentication": (
      <AccountItemRow name="Multi-factor authentication" labelKey="mfa:Multi-factor authentication" block>
        <div className="space-y-2">
          <div className="divide-y rounded-lg border">
            {visibleMfaItems.length === 0 ? (
              <div className="p-4 text-center text-sm text-muted-foreground">
                {i18next.t("general:No data")}
              </div>
            ) : (
              visibleMfaItems.map((item: any) => (
                <div key={item.mfaType} className="flex flex-wrap items-center gap-2 p-3">
                  <span className="text-sm font-medium">{item.mfaType}</span>
                  {item.secret ? (
                    <span className="truncate text-xs text-muted-foreground">{item.secret}</span>
                  ) : null}
                  <span className="flex-1" />
                  {item.enabled ? (
                    <>
                      <Badge variant="success">{i18next.t("general:Enabled")}</Badge>
                      {item.isPreferred ? (
                        <Badge>{i18next.t("mfa:preferred")}</Badge>
                      ) : (
                        <Button size="sm" onClick={() => setPreferredMfa(item.mfaType)}>
                          {i18next.t("mfa:Set preferred")}
                        </Button>
                      )}
                    </>
                  ) : (
                    <Badge variant="secondary">{i18next.t("general:Disabled")}</Badge>
                  )}
                  {/* an admin can turn on another user's email/SMS factor without
                      their code; TOTP always needs the user's own authenticator */}
                  {!item.enabled && !isSelf && isAdmin && item.mfaType !== TotpMfaType ? (
                    <EnableMfaButton user={user} mfaType={item.mfaType} onSuccess={reload} />
                  ) : null}
                  {isSelf ? (
                    <Button variant="outline" size="sm" asChild>
                      <Link to={`/mfa/setup?mfaType=${item.mfaType}`}>
                        {i18next.t(item.enabled ? "general:Edit" : "mfa:Setup")}
                      </Link>
                    </Button>
                  ) : null}
                </div>
              ))
            )}
          </div>
          <div className="flex gap-2">
            {mfaItems.some((item: any) => item.enabled) ? (
              <DisableMfaButton
                user={user}
                organization={userOrganization}
                isSelf={isSelf}
                mfaItems={mfaItems}
                onDisabled={setMfaItems}
              />
            ) : null}
          </div>
        </div>
      </AccountItemRow>

    ),
    "Roles": (
      <AccountItemRow name="Roles" labelKey="general:Roles">
        <div className="flex flex-wrap gap-1">
          {(user.roles ?? []).length === 0 ? (
            <span className="text-sm text-muted-foreground">{i18next.t("general:No data")}</span>
          ) : (
            (user.roles ?? []).map((role: any) => {
              const sourceGroups: string[] = role.sourceGroups ?? [];
              const key = `${role.owner}/${role.name}`;
              if (sourceGroups.length === 0) {
                return (
                  <Badge key={key} variant="secondary">
                    {role.name}
                  </Badge>
                );
              }
              return (
                <Tooltip key={key}>
                  <TooltipTrigger asChild>
                    <Badge variant="outline" className="cursor-default">
                      <Users className="h-3 w-3" />
                      {role.name}
                    </Badge>
                  </TooltipTrigger>
                  <TooltipContent>{`${i18next.t("general:Groups")}: ${sourceGroups.join(", ")}`}</TooltipContent>
                </Tooltip>
              );
            })
          )}
        </div>
      </AccountItemRow>
    ),
    "Permissions": (
      <AccountItemRow name="Permissions" labelKey="general:Permissions">
        <div className="flex flex-wrap gap-1">
          {(user.permissions ?? []).length === 0 ? (
            <span className="text-sm text-muted-foreground">{i18next.t("general:No data")}</span>
          ) : (
            (user.permissions ?? []).map((permission: any) => {
              const sourceGroups: string[] = permission.sourceGroups ?? [];
              const sourceRoles: string[] = permission.sourceRoles ?? [];
              const key = `${permission.owner}/${permission.name}`;
              if (sourceGroups.length === 0 && sourceRoles.length === 0) {
                return (
                  <Badge key={key} variant="secondary">
                    {permission.name}
                  </Badge>
                );
              }
              const sourceTexts: string[] = [];
              if (sourceRoles.length !== 0) {
                sourceTexts.push(`${i18next.t("general:Roles")}: ${sourceRoles.join(", ")}`);
              }
              if (sourceGroups.length !== 0) {
                sourceTexts.push(`${i18next.t("general:Groups")}: ${sourceGroups.join(", ")}`);
              }
              return (
                <Tooltip key={key}>
                  <TooltipTrigger asChild>
                    <Badge variant="outline" className="cursor-default">
                      {sourceRoles.length !== 0 ? <ShieldCheck className="h-3 w-3" /> : <Users className="h-3 w-3" />}
                      {permission.name}
                    </Badge>
                  </TooltipTrigger>
                  <TooltipContent>{sourceTexts.join(" | ")}</TooltipContent>
                </Tooltip>
              );
            })
          )}
        </div>
      </AccountItemRow>
    ),
    "Register type": (
      <AccountItemRow name="Register type" labelKey="user:Register type">
        <Input value={user.registerType ?? ""} disabled />
      </AccountItemRow>
    ),
    "Register source": (
      <AccountItemRow name="Register source" labelKey="user:Register source">
        <Input value={user.registerSource ?? ""} disabled />
      </AccountItemRow>
    ),
    // linking and unlinking go through the saved user, so they need the user to exist
    "3rd-party logins": mode === "add" || application === null ? null : (
      <AccountItemRow name="3rd-party logins" labelKey="user:3rd-party logins" block>
        <ThirdPartyLogins
          user={user}
          application={application}
          account={account}
          onUnlinked={reload}
        />
      </AccountItemRow>
    ),
    "Consents": (
      <AccountItemRow name="Consents" labelKey="consent:Consents" block>
        <ConsentTable table={user.applicationScopes ?? []} onUpdateTable={reload} />
      </AccountItemRow>
    ),
    // only the user can list and end its own sessions, administrators use the Sessions page
    "Sessions": isSelf && mode !== "add" ? (
      <AccountItemRow name="Sessions" labelKey="general:Sessions" block>
        <MySessionTable />
      </AccountItemRow>
    ) : null,
    // what acts for the user is the user's to see and stop, administrators use the AI Connections page
    "AI apps": isSelf && mode !== "add" ? (
      <AccountItemRow name="AI apps" labelKey="agent:AI apps" block>
        <MyAgentConnections />
      </AccountItemRow>
    ) : null,
    "Connected accounts": isSelf && mode !== "add" ? (
      <AccountItemRow name="Connected accounts" labelKey="agent:Connected accounts" block>
        <MyVaultCredentials />
      </AccountItemRow>
    ) : null,
    "Approvals": isSelf && mode !== "add" ? (
      <AccountItemRow name="Approvals" labelKey="agent:Approvals" block>
        <MyCibaRequests />
      </AccountItemRow>
    ) : null,
  };

  // organizations whose account items predate these rows still see them, in the first tab
  const configuredItemNames = new Set(((userOrganization?.accountItems ?? []) as any[]).map((item) => item.name));
  const extraRows = Object.entries(extraInputs)
    .filter(([name]) => !configuredItemNames.has(name))
    .map(([name, input]) => (
      <AccountItemRow key={name} labelKey={`user:${name}`}>
        {input}
      </AccountItemRow>
    ));

  // `organization.accountItems` decides which rows appear, in which order and
  // under which tab, exactly as getUniqueTabs()/getAccountItemsByTab() do in
  // web/src/UserEditPage.js.
  const visibleAccountItems = ((userOrganization?.accountItems ?? []) as any[]).filter((item) =>
    isAccountItemVisible(item, {isAdmin, isSelfOrAdmin, user}),
  );
  const tabNames = Array.from(new Set(visibleAccountItems.map((item: any) => item.tab || ""))).sort((a, b) => {
    // the unnamed tab always comes first
    if (a === "") {
      return -1;
    }
    if (b === "") {
      return 1;
    }
    return a.localeCompare(b);
  });
  const rowsOfTab = (tab: string) =>
    visibleAccountItems
      .filter((item: any) => (item.tab || "") === tab)
      .map((item: any) => <React.Fragment key={item.name}>{rows[item.name]}</React.Fragment>);
  const tabValues = tabNames.map((tab) => tab || DEFAULT_TAB);
  // a stale hash would otherwise leave every tab closed
  const currentTab = tabValues.includes(activeTab) ? activeTab : tabValues[0];

  return (
    <EditPageShell
      // the antd page calls it "My Account" when you are looking at yourself
      title={`${i18next.t(
        mode === "add" ? "user:New User" : isSelf ? "account:My Account" : getModeTitleKey("user:Edit User", mode),
      )} - ${user.displayName || user.name}`}
      mode={mode}
      backTo={self ? "/" : "/users"}
      onSave={save}
      saving={saving}
    >
      {addingToBuiltIn && builtInOrganization && !builtInOrganization.hasPrivilegeConsent ? (
        <Alert variant="warning" className="mb-4">
          <AlertTitle>{i18next.t("user:Users in built-in are global administrators")}</AlertTitle>
          <AlertDescription>
            <p>
              {i18next.t(
                "user:A user in the built-in organization can manage every organization, application and user of this Casdoor, so adding users to built-in is turned off. To let a colleague manage your own users and applications, create an organization and add them to it as an admin (turn on \"Is admin\").",
              )}
            </p>
            <div className="mt-3 flex flex-wrap gap-2">
              <Button size="sm" asChild>
                <Link to="/organizations">{i18next.t("user:Create an organization instead")}</Link>
              </Button>
              <ConfirmButton
                size="sm"
                variant="outline"
                destructive={false}
                title={i18next.t("user:Allow adding global administrators?")}
                description={i18next.t(
                  "user:This turns on \"Has privilege consent\" for the built-in organization. Every user you add to built-in will be able to manage this whole Casdoor.",
                )}
                onConfirm={allowBuiltInUsers}
              >
                {i18next.t("user:Allow adding users to built-in")}
              </ConfirmButton>
              <Button size="sm" variant="ghost" asChild>
                <a href="https://casdoor.ai/docs/basic/core-concepts#how-does-casdoor-manage-itself" target="_blank" rel="noreferrer">
                  {i18next.t("general:Learn more")}
                </a>
              </Button>
            </div>
          </AlertDescription>
        </Alert>
      ) : null}
      {isSelf && user.needUpdatePassword ? (
        <Alert variant="warning" className="mb-4">
          <AlertTitle>{i18next.t("user:You need to update your password")}</AlertTitle>
          <AlertDescription>
            {i18next.t(
              "user:Your password must be updated before you can continue to use your account, please click the \"Modify password...\" button below",
            )}
          </AlertDescription>
        </Alert>
      ) : null}
      <AccountItemsProvider
        organization={userOrganization}
        isAdmin={isAdmin}
        isSelfOrAdmin={isSelfOrAdmin}
        user={user}
      >
        {configuredItemNames.size === 0 ? (
          // the organization configures no account items (or has not loaded yet);
          // showing every row beats showing an empty form
          <div className={formGridClass}>
            {Object.entries(rows).map(([name, row]) => <React.Fragment key={name}>{row}</React.Fragment>)}
          </div>
        ) : tabNames.length <= 1 ? (
          <div className={formGridClass}>
            {rowsOfTab(tabNames[0] ?? "")}
            {extraRows}
          </div>
        ) : (
          <Tabs value={currentTab} onValueChange={selectTab}>
            <TabsList className="mb-2 flex-wrap">
              {tabNames.map((tab) => (
                <TabsTrigger key={tab} value={tab || DEFAULT_TAB}>
                  {tab === "" ? i18next.t("general:Default") : tab}
                </TabsTrigger>
              ))}
            </TabsList>
            {tabNames.map((tab) => (
              <TabsContent key={tab} value={tab || DEFAULT_TAB} className={formGridClass}>
                {rowsOfTab(tab)}
                {tab === tabNames[0] ? extraRows : null}
              </TabsContent>
            ))}
          </Tabs>
        )}
      </AccountItemsProvider>
      {isSelf ? (
        <div className={formGridClass}>
          <PersonalDataActions user={user} organization={userOrganization} />
        </div>
      ) : null}
    </EditPageShell>
  );
}

/** the well-known logo of an MFA issuer, falling back to a generic one */
function IssuerLogo({issuer}: {issuer?: string}) {
  const src = issuer
    ? `${Setting.StaticBaseUrl}/img/social_${issuer.toLowerCase()}.png`
    : `${Setting.StaticBaseUrl}/img/social_default.png`;
  return (
    <img
      className="h-9 w-9 rounded"
      src={src}
      alt={issuer ?? "default"}
      onError={(e) => {
        (e.currentTarget as HTMLImageElement).src = `${Setting.StaticBaseUrl}/img/social_default.png`;
      }}
    />
  );
}

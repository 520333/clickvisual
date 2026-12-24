import IconFont from "@/components/IconFont";
import thirdPartyStyles from "@/pages/User/Login/ThirdParty/index.less";
import { Button, Divider } from "antd";
import { useIntl } from "umi";

const ICONS: Record<string, string> = {
  gitlab: "icon-Gitlab",
  github: "icon-GitHub",
};

/** The first method is the main button of the page. Shows nothing without any. */
const LoginThirdParty = ({ methods }: { methods: string[] }) => {
  const i18n = useIntl();
  if (methods.length === 0) {
    return null;
  }
  return (
    <div className={thirdPartyStyles.thirdParty}>
      {methods.map((method, index) => (
        <Button
          key={method}
          block
          type={index === 0 ? "primary" : "default"}
          icon={ICONS[method] ? <IconFont type={ICONS[method]} /> : undefined}
          onClick={() => {
            window.open(
              (process.env.PUBLIC_PATH || "/") + `api/admin/login/${method}`,
              "_self"
            );
          }}
        >
          {i18n.formatMessage({ id: `login.thirdParty.${method}` })}
        </Button>
      ))}
      <Divider className={thirdPartyStyles.divider}>
        {i18n.formatMessage({ id: "login.divider" })}
      </Divider>
    </div>
  );
};

export default LoginThirdParty;

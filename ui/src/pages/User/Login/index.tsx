import LoginContext from "@/pages/User/Login/Context";
import loginStyles from "@/pages/User/Login/index.less";
import LoginThirdParty from "@/pages/User/Login/ThirdParty";
import { FetchLoginMethods } from "@/services/users";
import { useModel } from "@umijs/max";
import { Spin } from "antd";
import { useEffect, useState } from "react";

const Login = () => {
  const { doEnvironmentalAudit } = useModel("install");
  const { currentUser } = useModel("@@initialState").initialState || {};

  useEffect(() => {
    if (!currentUser) doEnvironmentalAudit.run();
  }, []);

  // undefined until the server answered, so that the buttons do not jump around
  const [methods, setMethods] = useState<string[]>();
  useEffect(() => {
    FetchLoginMethods()
      .then((res) => setMethods(res?.code === 0 ? res.data ?? [] : []))
      // the password login has to work in any case
      .catch(() => setMethods([]));
  }, []);

  return (
    <div className={loginStyles.loginMain}>
      {methods ? (
        <>
          <LoginThirdParty methods={methods} />
          <LoginContext primary={methods.length === 0} />
        </>
      ) : (
        <Spin />
      )}
    </div>
  );
};
export default Login;

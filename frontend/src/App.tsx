import { ChangeEvent, useEffect, useState } from "react";
import {
  GetFactProviders,
  OpenFactProviderFolder,
  SetEmulatorClient,
  SetReadPlan,
} from "../wailsjs/go/main/App";
import { repo } from "../wailsjs/go/models";
import { Environment, EventsOn } from "../wailsjs/runtime";
import "./App.css";
import Provider = repo.Provider;

enum EmulatorClient {
  RetroArch = "retroarch",
  NWA = "nwa",
  QUSB2SNES = "qusb2snes",
  LinuxMem = "linuxmem",
}

enum ConnectionStatus {
  Disconnected = 0,
  Connected = 1,
  Reconnecting = 2,
  WaitingForGame,
}

type ConnectionState = {
  connection_status: ConnectionStatus;
  message: string;
};

function useWailsEvent<T>(event: string, handler: (payload: T) => void) {
  useEffect(() => {
    return EventsOn(event, handler);
  }, [event]);
}

const layoutKey = "factfinder.sideBySide";

function Readings({ title, rows }: { title: string; rows: string[][] }) {
  return (
    <table>
      <caption>{title}</caption>
      <tbody>
        {rows.map(([name, value]) => (
          <tr key={name}>
            <th scope="row">{name}</th>
            <td>{value}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function App() {
  const [sideBySide, setSideBySide] = useState(() => {
    try {
      return localStorage.getItem(layoutKey) === "true";
    } catch {
      return false;
    }
  });

  const changeLayout = (enabled: boolean) => {
    setSideBySide(enabled);
    try {
      localStorage.setItem(layoutKey, String(enabled));
    } catch {
      // Keep the layout usable when the webview disables storage.
    }
  };

  const [isLinux, setIsLinux] = useState(false);
  const [providers, setProviders] = useState<Provider[]>([]);
  const [emulatorState, setEmulatorState] = useState<Array<Array<string>>>([]);
  const [emulatorValues, setEmulatorValues] = useState<Array<Array<string>>>(
    [],
  );

  const [emulatorConnection, setEmulatorConnection] = useState<ConnectionState>(
    {
      connection_status: ConnectionStatus.Disconnected,
      message: "Emulator Not Found",
    },
  );

  const [openSplitConnection, setOpenSplitConnection] =
    useState<ConnectionState>({
      connection_status: ConnectionStatus.Disconnected,
      message: "Opensplit Not Found",
    });

  const [selectedClient, setSelectedClient] = useState<EmulatorClient>(
    EmulatorClient.RetroArch,
  );

  useWailsEvent<ConnectionState>("emulator:connection", setEmulatorConnection);

  useWailsEvent<ConnectionState>(
    "opensplit:connection",
    setOpenSplitConnection,
  );

  useWailsEvent<Array<Array<string>>>("emulator:state", setEmulatorState);

  useWailsEvent<Array<Array<string>>>("emulator:values", setEmulatorValues);

  useEffect(() => {
    let mounted = true;

    (async () => {
      try {
        const [result, env] = await Promise.all([
          GetFactProviders(),
          Environment(),
        ]);

        if (mounted) {
          setProviders(result);
          setIsLinux(env.platform === "linux");
        }
      } catch (err) {
        console.error(err);
      }
    })();

    return () => {
      mounted = false;
    };
  }, []);

  const changeProvider = async (e: ChangeEvent<HTMLSelectElement>) => {
    try {
      await SetReadPlan(e.target.value);
    } catch (err) {
      console.error(err);
    }
  };

  const getStatusColor = (state: ConnectionStatus) => {
    switch (state) {
      case ConnectionStatus.Disconnected:
        return "red";
      case ConnectionStatus.Connected:
        return "#00FF00";
      case ConnectionStatus.Reconnecting:
        return "yellow";
      case ConnectionStatus.WaitingForGame:
        return "orange";
    }
  };

  return (
    <div id="App">
      <div style={{ marginTop: "10px", marginBottom: "10px" }}>
        <select
          value={selectedClient}
          onChange={async (e) => {
            const client = e.target.value as EmulatorClient;

            if (client === selectedClient) {
              return;
            }

            setSelectedClient(client);
            await SetEmulatorClient(client);
          }}
        >
          <option value={EmulatorClient.RetroArch}>RetroArch</option>
          <option value={EmulatorClient.NWA}>NWA</option>
          <option value={EmulatorClient.QUSB2SNES}>QUSB2SNES</option>
          {isLinux && (
            <option value={EmulatorClient.LinuxMem}>Linux-Proton</option>
          )}
        </select>
      </div>
      <div>
        <select onChange={changeProvider}>
          <option value="">Select a Fact Provider</option>
          <option value="">---</option>
          {providers.map((provider: Provider) => (
            <option key={provider.FilePath} value={provider.FilePath}>
              {provider.Name}
            </option>
          ))}
        </select>
      </div>

      <div style={{ marginTop: "20px" }}>
        <button
          onClick={async () => {
            try {
              await OpenFactProviderFolder();
            } catch (err) {
              console.error(err);
            }
          }}
        >
          Open Fact Provider Folder
        </button>
      </div>
      <hr />
      <div
        style={{
          display: "flex",
          width: "100%",
          justifyContent: "center",
          marginTop: "20px",
        }}
        className="status"
      >
        <table>
          <tbody>
            <tr>
              <td>
                <div
                  style={{
                    backgroundColor: getStatusColor(
                      emulatorConnection.connection_status,
                    ),
                    borderRadius: "20px",
                    height: "15px",
                    width: "15px",
                  }}
                ></div>
              </td>
              <td>{emulatorConnection.message}</td>
            </tr>

            <tr>
              <td>
                <div
                  style={{
                    backgroundColor: getStatusColor(
                      openSplitConnection.connection_status,
                    ),
                    borderRadius: "20px",
                    height: "15px",
                    width: "15px",
                  }}
                ></div>
              </td>
              <td>{openSplitConnection.message}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <hr />
      <label className="layout-toggle">
        <input
          type="checkbox"
          checked={sideBySide}
          onChange={(event) => changeLayout(event.target.checked)}
        />
        Show State and Watches side by side
      </label>
      <div className={sideBySide ? "readings readings-columns" : "readings"}>
        <Readings title="State" rows={emulatorState} />
        <Readings title="Watches" rows={emulatorValues} />
      </div>
    </div>
  );
}

export default App;

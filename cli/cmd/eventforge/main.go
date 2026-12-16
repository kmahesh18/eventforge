package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const cliVersion = "0.4.0"

type cliConfig struct {
	APIURL    string `json:"api_url"`
	APIKey    string `json:"api_key"`
	ProjectID string `json:"project_id,omitempty"`
}

var (
	flagAPIURL  string
	flagAPIKey  string
	flagProject string
	flagJSON    bool
)

func configPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "eventforge", "config.json")
}

func loadConfig() cliConfig {
	cfg := cliConfig{APIURL: "http://127.0.0.1:8080"}
	if raw, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(raw, &cfg)
	}
	if envURL := os.Getenv("EVENTFORGE_API_URL"); envURL != "" {
		cfg.APIURL = envURL
	}
	if envKey := os.Getenv("EVENTFORGE_API_KEY"); envKey != "" {
		cfg.APIKey = envKey
	}
	if envProj := os.Getenv("EVENTFORGE_PROJECT_ID"); envProj != "" {
		cfg.ProjectID = envProj
	}
	if flagAPIURL != "" {
		cfg.APIURL = flagAPIURL
	}
	if flagAPIKey != "" {
		cfg.APIKey = flagAPIKey
	}
	if flagProject != "" {
		cfg.ProjectID = flagProject
	}
	cfg.APIURL = strings.TrimRight(cfg.APIURL, "/")
	return cfg
}

func saveConfig(cfg cliConfig) error {
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, raw, 0o600)
}

func apiRequest(cfg cliConfig, method, path string, body any) ([]byte, int, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, cfg.APIURL+path, rdr)
	if err != nil {
		return nil, 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	if cfg.ProjectID != "" {
		req.Header.Set("X-Project-ID", cfg.ProjectID)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode >= 400 {
		return data, resp.StatusCode, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return data, resp.StatusCode, nil
}

func uploadFile(cfg cliConfig, filePath string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filepath.Base(filePath))
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(fw, f); err != nil {
		return "", err
	}
	_ = mw.Close()

	req, err := http.NewRequest(http.MethodPost, cfg.APIURL+"/api/v1/artifacts", &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	if cfg.ProjectID != "" {
		req.Header.Set("X-Project-ID", cfg.ProjectID)
	}
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("upload HTTP %d: %s", resp.StatusCode, string(raw))
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

func downloadArtifact(cfg cliConfig, artifactID, outPath string) error {
	req, err := http.NewRequest(http.MethodGet, cfg.APIURL+"/api/v1/artifacts/"+artifactID+"/download", nil)
	if err != nil {
		return err
	}
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	if cfg.ProjectID != "" {
		req.Header.Set("X-Project-ID", cfg.ProjectID)
	}
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("download HTTP %d: %s", resp.StatusCode, string(b))
	}
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}

func printOutput(raw []byte) {
	if flagJSON {
		fmt.Println(string(raw))
		return
	}
	var pretty bytes.Buffer
	if json.Indent(&pretty, raw, "", "  ") == nil {
		fmt.Println(pretty.String())
		return
	}
	fmt.Println(string(raw))
}

func main() {
	root := &cobra.Command{
		Use:   "eventforge",
		Short: "EventForge distributed background job & workflow CLI",
	}
	root.PersistentFlags().StringVar(&flagAPIURL, "api-url", "", "EventForge API base URL (default http://127.0.0.1:8080)")
	root.PersistentFlags().StringVar(&flagAPIKey, "api-key", "", "EventForge scoped API key (or EVENTFORGE_API_KEY)")
	root.PersistentFlags().StringVar(&flagProject, "project", "", "Active project UUID")
	root.PersistentFlags().BoolVar(&flagJSON, "json", false, "Emit compact JSON output")

	root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Print EventForge CLI version",
		Run: func(_ *cobra.Command, _ []string) {
			fmt.Printf("eventforge cli v%s\n", cliVersion)
		},
	})

	// login / logout / whoami
	loginCmd := &cobra.Command{
		Use:   "login",
		Short: "Save API key and endpoint locally (~/.config/eventforge/config.json, 0600)",
		RunE: func(_ *cobra.Command, _ []string) error {
			cfg := loadConfig()
			if cfg.APIKey == "" {
				return errors.New("provide --api-key or set EVENTFORGE_API_KEY")
			}
			if _, _, err := apiRequest(cfg, http.MethodGet, "/api/v1/auth/me", nil); err != nil {
				return fmt.Errorf("authentication check failed: %w", err)
			}
			if err := saveConfig(cfg); err != nil {
				return err
			}
			prefix := cfg.APIKey
			if len(prefix) > 14 {
				prefix = prefix[:14] + "..."
			}
			fmt.Printf("Logged in to %s (key %s)\n", cfg.APIURL, prefix)
			return nil
		},
	}
	root.AddCommand(loginCmd)

	root.AddCommand(&cobra.Command{
		Use:   "logout",
		Short: "Remove saved local CLI credentials",
		RunE: func(_ *cobra.Command, _ []string) error {
			_ = os.Remove(configPath())
			fmt.Println("Removed local EventForge CLI credentials.")
			return nil
		},
	})

	root.AddCommand(&cobra.Command{
		Use:   "whoami",
		Short: "Show current authenticated identity and active project",
		RunE: func(_ *cobra.Command, _ []string) error {
			raw, _, err := apiRequest(loadConfig(), http.MethodGet, "/api/v1/auth/me", nil)
			if err != nil {
				return err
			}
			printOutput(raw)
			return nil
		},
	})

	// projects
	projCmd := &cobra.Command{Use: "projects", Short: "Manage EventForge projects"}
	projCmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List accessible projects",
		RunE: func(_ *cobra.Command, _ []string) error {
			raw, _, err := apiRequest(loadConfig(), http.MethodGet, "/api/v1/projects", nil)
			if err != nil {
				return err
			}
			printOutput(raw)
			return nil
		},
	})
	projCmd.AddCommand(&cobra.Command{
		Use:   "create [name]",
		Short: "Create a new project",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			raw, _, err := apiRequest(loadConfig(), http.MethodPost, "/api/v1/projects", map[string]string{"name": args[0]})
			if err != nil {
				return err
			}
			printOutput(raw)
			return nil
		},
	})
	projCmd.AddCommand(&cobra.Command{
		Use:   "use [project-id]",
		Short: "Set active default project in local CLI config",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg := loadConfig()
			cfg.ProjectID = args[0]
			if err := saveConfig(cfg); err != nil {
				return err
			}
			fmt.Printf("Active project set to %s\n", args[0])
			return nil
		},
	})
	root.AddCommand(projCmd)

	// workers
	workersCmd := &cobra.Command{Use: "workers", Short: "Inspect connected Go and Rust workers"}
	workersCmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List registered workers",
		RunE: func(_ *cobra.Command, _ []string) error {
			raw, _, err := apiRequest(loadConfig(), http.MethodGet, "/api/v1/workers", nil)
			if err != nil {
				return err
			}
			printOutput(raw)
			return nil
		},
	})
	root.AddCommand(workersCmd)

	// artifacts
	artCmd := &cobra.Command{Use: "artifacts", Short: "Upload and download artifacts"}
	artCmd.AddCommand(&cobra.Command{
		Use:   "upload [file]",
		Short: "Upload a local file as an artifact",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			id, err := uploadFile(loadConfig(), args[0])
			if err != nil {
				return err
			}
			fmt.Printf("{\"id\":%q}\n", id)
			return nil
		},
	})
	var dlOut string
	dlArtCmd := &cobra.Command{
		Use:   "download [artifact-id]",
		Short: "Download an artifact by ID",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			if dlOut == "" {
				dlOut = args[0] + ".bin"
			}
			if err := downloadArtifact(loadConfig(), args[0], dlOut); err != nil {
				return err
			}
			fmt.Printf("Saved artifact to %s\n", dlOut)
			return nil
		},
	}
	dlArtCmd.Flags().StringVarP(&dlOut, "output", "o", "", "Output file path")
	artCmd.AddCommand(dlArtCmd)
	root.AddCommand(artCmd)

	// jobs
	jobsCmd := &cobra.Command{Use: "jobs", Short: "Manage and watch background jobs"}
	jobsCmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List recent jobs",
		RunE: func(_ *cobra.Command, _ []string) error {
			raw, _, err := apiRequest(loadConfig(), http.MethodGet, "/api/v1/jobs?limit=20", nil)
			if err != nil {
				return err
			}
			printOutput(raw)
			return nil
		},
	})
	jobsCmd.AddCommand(&cobra.Command{
		Use:   "get [job-id]",
		Short: "Fetch job details",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			raw, _, err := apiRequest(loadConfig(), http.MethodGet, "/api/v1/jobs/"+args[0], nil)
			if err != nil {
				return err
			}
			printOutput(raw)
			return nil
		},
	})
	jobsCmd.AddCommand(&cobra.Command{
		Use:   "cancel [job-id]",
		Short: "Cancel a running or queued job",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			raw, _, err := apiRequest(loadConfig(), http.MethodPost, "/api/v1/jobs/"+args[0]+"/cancel", nil)
			if err != nil {
				return err
			}
			printOutput(raw)
			return nil
		},
	})
	jobsCmd.AddCommand(&cobra.Command{
		Use:   "retry [job-id]",
		Short: "Retry a failed or cancelled job",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			raw, _, err := apiRequest(loadConfig(), http.MethodPost, "/api/v1/jobs/"+args[0]+"/retry", nil)
			if err != nil {
				return err
			}
			printOutput(raw)
			return nil
		},
	})
	jobsCmd.AddCommand(&cobra.Command{
		Use:   "watch [job-id]",
		Short: "Poll a job until completion",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg := loadConfig()
			for {
				raw, _, err := apiRequest(cfg, http.MethodGet, "/api/v1/jobs/"+args[0], nil)
				if err != nil {
					return err
				}
				var j struct {
					Status string `json:"status"`
				}
				_ = json.Unmarshal(raw, &j)
				if j.Status == "succeeded" || j.Status == "failed" || j.Status == "dead_lettered" || j.Status == "cancelled" {
					printOutput(raw)
					if j.Status != "succeeded" {
						return fmt.Errorf("job ended with status %s", j.Status)
					}
					return nil
				}
				time.Sleep(400 * time.Millisecond)
			}
		},
	})
	root.AddCommand(jobsCmd)

	// Convenient `eventforge run <operation> --file <path>` command
	var runFile, runRuntime, runPriority, runOutput string
	var runWidth, runQuality int
	var runWait bool
	runCmd := &cobra.Command{
		Use:   "run [job-type]",
		Short: "Upload a file, submit a job, and optionally wait & download output",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg := loadConfig()
			if runFile == "" {
				return errors.New("--file is required")
			}
			artID, err := uploadFile(cfg, runFile)
			if err != nil {
				return err
			}
			payload := map[string]any{}
			switch args[0] {
			case "image.resize":
				payload["width"] = runWidth
				payload["preserve_aspect_ratio"] = true
			case "image.compress":
				payload["quality"] = runQuality
			case "image.thumbnail":
				payload["size"] = runWidth
			}
			raw, _, err := apiRequest(cfg, http.MethodPost, "/api/v1/jobs", map[string]any{
				"type":              args[0],
				"input_artifact_id": artID,
				"requested_runtime": runRuntime,
				"priority":          runPriority,
				"payload":           payload,
			})
			if err != nil {
				return err
			}
			var j struct {
				ID               string `json:"id"`
				Status           string `json:"status"`
				OutputArtifactID string `json:"output_artifact_id"`
			}
			_ = json.Unmarshal(raw, &j)
			if !runWait {
				printOutput(raw)
				return nil
			}
			for {
				pollRaw, _, err := apiRequest(cfg, http.MethodGet, "/api/v1/jobs/"+j.ID, nil)
				if err != nil {
					return err
				}
				_ = json.Unmarshal(pollRaw, &j)
				if j.Status == "succeeded" || j.Status == "failed" || j.Status == "dead_lettered" || j.Status == "cancelled" {
					if runOutput != "" && j.OutputArtifactID != "" {
						if err := downloadArtifact(cfg, j.OutputArtifactID, runOutput); err != nil {
							return err
						}
					}
					printOutput(pollRaw)
					if j.Status != "succeeded" {
						return fmt.Errorf("job ended with status %s", j.Status)
					}
					return nil
				}
				time.Sleep(300 * time.Millisecond)
			}
		},
	}
	runCmd.Flags().StringVar(&runFile, "file", "", "Input file path")
	runCmd.Flags().StringVar(&runRuntime, "runtime", "auto", "Execution runtime (auto|go|rust)")
	runCmd.Flags().StringVar(&runPriority, "priority", "normal", "Priority lane (low|normal|high|critical)")
	runCmd.Flags().IntVar(&runWidth, "width", 640, "Target width/size for image operations")
	runCmd.Flags().IntVar(&runQuality, "quality", 75, "JPEG quality for compression")
	runCmd.Flags().BoolVar(&runWait, "wait", true, "Wait for job completion")
	runCmd.Flags().StringVarP(&runOutput, "output", "o", "", "Download output artifact to path")
	root.AddCommand(runCmd)

	// workflows
	wfCmd := &cobra.Command{Use: "workflows", Short: "Manage and run DAG workflows"}
	wfCmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List workflows in active project",
		RunE: func(_ *cobra.Command, _ []string) error {
			raw, _, err := apiRequest(loadConfig(), http.MethodGet, "/api/v1/workflows", nil)
			if err != nil {
				return err
			}
			printOutput(raw)
			return nil
		},
	})
	wfCmd.AddCommand(&cobra.Command{
		Use:   "run [workflow-id]",
		Short: "Trigger a workflow run",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			raw, _, err := apiRequest(loadConfig(), http.MethodPost, "/api/v1/workflows/"+args[0]+"/runs", map[string]any{})
			if err != nil {
				return err
			}
			printOutput(raw)
			return nil
		},
	})
	root.AddCommand(wfCmd)

	// schedules
	schedCmd := &cobra.Command{Use: "schedules", Short: "Manage durable schedules"}
	schedCmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List schedules in active project",
		RunE: func(_ *cobra.Command, _ []string) error {
			raw, _, err := apiRequest(loadConfig(), http.MethodGet, "/api/v1/schedules", nil)
			if err != nil {
				return err
			}
			printOutput(raw)
			return nil
		},
	})
	schedCmd.AddCommand(&cobra.Command{
		Use:   "pause [schedule-id]",
		Short: "Pause a schedule",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			raw, _, err := apiRequest(loadConfig(), http.MethodPost, "/api/v1/schedules/"+args[0]+"/pause", nil)
			if err != nil {
				return err
			}
			printOutput(raw)
			return nil
		},
	})
	schedCmd.AddCommand(&cobra.Command{
		Use:   "resume [schedule-id]",
		Short: "Resume a paused schedule",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			raw, _, err := apiRequest(loadConfig(), http.MethodPost, "/api/v1/schedules/"+args[0]+"/resume", nil)
			if err != nil {
				return err
			}
			printOutput(raw)
			return nil
		},
	})
	root.AddCommand(schedCmd)

	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}

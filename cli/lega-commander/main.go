// Package main is the main package of lega-commander command-line tool, containing "files", "resumables" and "uploads"
// commands implementations along with additional helper methods.
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/files"
	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/resuming"
	"github.com/ELIXIR-NO/FEGA-Norway/cli/lega-commander/streaming"
	"github.com/jessevdk/go-flags"
	"github.com/logrusorgru/aurora/v4"
)

var (
	version = "dev"
	date    = "unknown"
)

const (
	inboxCommand       = "inbox"
	outboxCommand      = "outbox"
	resumablesCommand  = "resumables"
	uploadCommand      = "upload"
	downloadCommand    = "download"
	maxPerPageLimit    = 10000
	interactivePerPage = 100
)

var inboxOptions struct {
	List    bool   `short:"l" long:"list" description:"Lists uploaded files"`
	Delete  string `short:"d" long:"delete" description:"Deletes uploaded file by name"`
	PerPage int    `short:"p" long:"per-page" default:"1000" description:"Items per page (max 10000)"`
	// Pagination note: --page is user-facing and 1-based (page=1 is the first page).
	// Internally we convert to 0-based before calling the proxy/TSD API.
	Page int  `long:"page"             default:"1"    description:"Page number"`
	All  bool `long:"all"                          description:"Fetch *every* page in 10000-sized batches and print all files without interactive paging. Ignores --page and --per-page."`
}

var inboxOptionsParser = flags.NewParser(&inboxOptions, flags.None)

var outboxOptions struct {
	List    bool `short:"l" long:"list" description:"Lists exported files"`
	PerPage int  `short:"p" long:"per-page" default:"1000" description:"Items per page (max 10000)"`
	Page    int  `long:"page"             default:"1"    description:"Page number"`
	All     bool `long:"all"                          description:"Fetch *every* page in 10000-sized batches and print all files without interactive paging. Ignores --page and --per-page."`
}

var outboxOptionsParser = flags.NewParser(&outboxOptions, flags.None)

var resumablesOptions struct {
	List   bool   `short:"l" long:"list" description:"Lists resumable uploads"`
	Delete string `short:"d" long:"delete" description:"Deletes resumable upload by ID"`
}

var resumablesOptionsParser = flags.NewParser(&resumablesOptions, flags.None)

var uploadingOptions struct {
	FileName         string `short:"f"  long:"file" description:"File or folder to upload" value-name:"FILE" required:"true"`
	Resume           bool   `short:"r" long:"resume" description:"Resumes interrupted upload"`
	Straight         bool   `long:"direct" description:"Upload the files without the proxy service;i.e. directly to tsd file api"`
	NoDuplicateCheck bool   `long:"no-duplicate-check" description:"Skip checking whether the file already exists in the inbox before upload"`
}

var uploadingOptionsParser = flags.NewParser(&uploadingOptions, flags.None)

var downloadingOptions struct {
	FileName string `short:"f"  long:"file" description:"File to download\t[optional]"`
	Straight bool   `long:"direct" description:"Download file contents directly from TSD. Outbox listing uses the FEGA proxy."`
}

var downloadingOptionsParser = flags.NewParser(&downloadingOptions, flags.None)

const (
	usageString        = "Usage:\n  lega-commander\n"
	applicationOptions = "Application Options"
)

func main() {
	args := os.Args
	if len(args) == 1 || args[1] == "-h" || args[1] == "--help" {
		fmt.Println(generateHelpMessage())
		os.Exit(0)
	}
	if args[1] == "-v" || args[1] == "--version" {
		fmt.Println(aurora.Blue(version))
		fmt.Println(aurora.Yellow(date))
		os.Exit(0)
	}
	fileManager, err := files.NewFileManager(nil)
	if err != nil {
		log.Fatal(aurora.Red(err))
	}
	commandName := args[1]
	switch commandName {
	case inboxCommand:
		_, err := inboxOptionsParser.Parse()
		if err != nil {
			log.Fatal(aurora.Red(err))
		}
		if inboxOptions.List {
			if !inboxOptions.All && inboxOptions.PerPage > maxPerPageLimit {
				log.Fatal(aurora.Red(fmt.Sprintf("--per-page cannot be greater than %d", maxPerPageLimit)))
			}
			if !inboxOptions.All && inboxOptions.Page < 1 {
				log.Fatal(aurora.Red("--page must be greater than or equal to 1"))
			}
			perPageOption := inboxOptionsParser.FindOptionByLongName("per-page")
			perPageProvided := perPageOption.IsSet() && !perPageOption.IsSetDefault()
			pageOption := inboxOptionsParser.FindOptionByLongName("page")
			pageProvided := pageOption.IsSet() && !pageOption.IsSetDefault()
			if inboxOptions.All {
				fileList, err := fileManager.ListFiles(true, 0, maxPerPageLimit, true)
				if err != nil {
					if _, ok := err.(*files.FolderNotFoundError); ok {
						fmt.Println("No files found in inbox.")
						return
					}
					log.Fatal(aurora.Red(err))
				}
				if err = printFileList(fileList); err != nil {
					log.Fatal(aurora.Red(err))
				}
				return
			}
			if perPageProvided && !pageProvided {
				err := listFilesInteractively(fileManager, true, 0, inboxOptions.PerPage)
				if err != nil {
					if _, ok := err.(*files.FolderNotFoundError); ok {
						fmt.Println("No files found in inbox.")
						return
					}
					log.Fatal(aurora.Red(err))
				}
				return
			}
			if !perPageProvided {
				err := listFilesInteractively(fileManager, true, inboxOptions.Page-1, interactivePerPage)
				if err != nil {
					if _, ok := err.(*files.FolderNotFoundError); ok {
						fmt.Println("No files found in inbox.")
						return
					}
					log.Fatal(aurora.Red(err))
				}
				return
			}
			fileList, err := fileManager.ListFiles(
				true,
				// Convert user-facing 1-based page to backend 0-based index.
				inboxOptions.Page-1,
				inboxOptions.PerPage,
				inboxOptions.All,
			)
			if err != nil {
				if _, ok := err.(*files.FolderNotFoundError); ok {
					fmt.Println("No files found in inbox.")
					return
				}
				log.Fatal(aurora.Red(err))
			}
			if err = printFileList(fileList); err != nil {
				log.Fatal(aurora.Red(err))
			}
		} else if inboxOptions.Delete != "" {
			err = fileManager.DeleteFile(inboxOptions.Delete)
			if err != nil {
				log.Fatal(aurora.Red(err))
			} else {
				fmt.Println(aurora.Green("Success"))
			}
		} else {
			log.Fatal(aurora.Red("none of the flags are selected"))
		}
	case outboxCommand:
		_, err := outboxOptionsParser.Parse()
		if err != nil {
			log.Fatal(aurora.Red(err))
		}
		if outboxOptions.List {
			if !outboxOptions.All && outboxOptions.PerPage > maxPerPageLimit {
				log.Fatal(aurora.Red(fmt.Sprintf("--per-page cannot be greater than %d", maxPerPageLimit)))
			}
			if !outboxOptions.All && outboxOptions.Page < 1 {
				log.Fatal(aurora.Red("--page must be greater than or equal to 1"))
			}
			perPageProvided := perPageFlagProvided(args[2:])
			pageProvided := pageFlagProvided(args[2:])
			if outboxOptions.All {
				fileList, err := fileManager.ListFiles(false, 0, maxPerPageLimit, true)
				if err != nil {
					if _, ok := err.(*files.FolderNotFoundError); ok {
						fmt.Println(aurora.Blue("Your outbox is empty: no files have been exported to you yet."))
						return
					}
					log.Fatal(aurora.Red(err))
				}
				if err = printFileList(fileList); err != nil {
					log.Fatal(aurora.Red(err))
				}
				return
			}
			if perPageProvided && !pageProvided {
				err := listFilesInteractively(fileManager, false, 0, outboxOptions.PerPage)
				if err != nil {
					if _, ok := err.(*files.FolderNotFoundError); ok {
						fmt.Println(aurora.Blue("Your outbox is empty: no files have been exported to you yet."))
						return
					}
					log.Fatal(aurora.Red(err))
				}
				return
			}
			if !perPageProvided {
				err := listFilesInteractively(fileManager, false, outboxOptions.Page-1, interactivePerPage)
				if err != nil {
					if _, ok := err.(*files.FolderNotFoundError); ok {
						fmt.Println(aurora.Blue("Your outbox is empty: no files have been exported to you yet."))
						return
					}
					log.Fatal(aurora.Red(err))
				}
				return
			}
			fileList, err := fileManager.ListFiles(
				false,
				// Convert user-facing 1-based page to backend 0-based index
				outboxOptions.Page-1,
				outboxOptions.PerPage,
				outboxOptions.All,
			)
			if err != nil {
				if _, ok := err.(*files.FolderNotFoundError); ok {
					fmt.Println(aurora.Blue("Your outbox is empty: no files have been exported to you yet."))
					return
				}
				log.Fatal(aurora.Red(err))
			}
			if err = printFileList(fileList); err != nil {
				log.Fatal(aurora.Red(err))
			}
		} else {
			log.Fatal(aurora.Red("none of the flags are selected"))
		}
	case resumablesCommand:
		_, err := resumablesOptionsParser.Parse()
		if err != nil {
			log.Fatal(aurora.Red(err))
		}
		resumablesManager, err := resuming.NewResumablesManager(nil)
		if err != nil {
			log.Fatal(aurora.Red(err))
		}
		if resumablesOptions.List {
			resumables, err := resumablesManager.ListResumables()
			if err != nil {
				log.Fatal(aurora.Red(err))
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 1, ' ', tabwriter.TabIndent)
			_, err = fmt.Fprintln(tw, aurora.Blue("File name\t File size\t Resumable ID"))
			if err != nil {
				log.Fatal(aurora.Red(err))
			}
			for _, resumable := range *resumables {
				_, err := fmt.Fprintln(tw, aurora.Blue(resumable.Name+"\t "+strconv.FormatInt(resumable.Size, 10)+" bytes"+"\t "+resumable.ID))
				if err != nil {
					log.Fatal(aurora.Red(err))
				}
			}
			err = tw.Flush()
			if err != nil {
				log.Fatal(aurora.Red(err))
			}
		} else if resumablesOptions.Delete != "" {
			err = resumablesManager.DeleteResumable(resumablesOptions.Delete)
			if err != nil {
				log.Fatal(aurora.Red(err))
			} else {
				fmt.Println(aurora.Green("Success"))
			}
		} else {
			log.Fatal(aurora.Red("none of the flags are selected"))
		}
	case uploadCommand:
		_, err := uploadingOptionsParser.Parse()
		if err != nil {
			log.Fatal(aurora.Red(err))
		}
		streamer, err := streaming.NewStreamer(nil, nil, nil, uploadingOptions.Straight)
		if err != nil {
			log.Fatal(aurora.Red(err))
		}
		err = streamer.Upload(
			uploadingOptions.FileName,
			uploadingOptions.Resume,
			uploadingOptions.Straight,
			uploadingOptions.NoDuplicateCheck,
		)
		if err != nil {
			log.Fatal(aurora.Red(err))
		}
	case downloadCommand:
		_, err := downloadingOptionsParser.Parse()
		if err != nil {
			log.Fatal(aurora.Red(err))
		}
		streamer, err := streaming.NewStreamer(nil, nil, nil, downloadingOptions.Straight)
		if err != nil {
			log.Fatal(aurora.Red(err))
		}
		if downloadingOptions.FileName == "" {
			fmt.Println(aurora.Blue("File to export is not specified. Downloading the whole outbox folder."))
			fileList, err := fileManager.ListFiles(false, 0, 10000, true)
			if err != nil {
				log.Fatal(aurora.Red(err))
			}
			for _, file := range *fileList {
				err = streamer.Download(file.FileName, downloadingOptions.Straight)
				if err != nil {
					log.Fatal(aurora.Red(err))
				}
			}
		} else {
			err = streamer.Download(downloadingOptions.FileName, downloadingOptions.Straight)
			if err != nil {
				log.Fatal(aurora.Red(err))
			}
		}
	default:
		log.Fatal(aurora.Red(fmt.Sprintf("command '%v' is not recognized", commandName)))
	}
}

func generateHelpMessage() string {
	header := "lega-commander [inbox | outbox | resumables | upload | download] <args>\n"

	buf := bytes.Buffer{}
	inboxOptionsParser.WriteHelp(&buf)
	inboxUsage := buf.String()
	inboxUsage = strings.Replace(inboxUsage, usageString, "", 1)
	inboxUsage = strings.Replace(inboxUsage, applicationOptions, " "+inboxCommand, 1)

	buf.Reset()
	outboxOptionsParser.WriteHelp(&buf)
	outboxUsage := buf.String()
	outboxUsage = strings.Replace(outboxUsage, usageString, "", 1)
	outboxUsage = strings.Replace(outboxUsage, applicationOptions, " "+outboxCommand, 1)

	buf.Reset()
	resumablesOptionsParser.WriteHelp(&buf)
	resumablesUsage := buf.String()
	resumablesUsage = strings.Replace(resumablesUsage, usageString, "", 1)
	resumablesUsage = strings.Replace(resumablesUsage, applicationOptions, " "+resumablesCommand, 1)

	buf.Reset()
	uploadingOptionsParser.WriteHelp(&buf)
	uploadingUsage := buf.String()
	uploadingUsage = strings.Replace(uploadingUsage, usageString, "", 1)
	uploadingUsage = strings.Replace(uploadingUsage, applicationOptions, " "+uploadCommand, 1)

	buf.Reset()
	downloadingOptionsParser.WriteHelp(&buf)
	downloadingUsage := buf.String()
	downloadingUsage = strings.Replace(downloadingUsage, usageString, "", 1)
	downloadingUsage = strings.Replace(downloadingUsage, applicationOptions, " "+downloadCommand, 1)

	return header + inboxUsage + outboxUsage + resumablesUsage + uploadingUsage + downloadingUsage
}

func perPageFlagProvided(commandArgs []string) bool {
	for i := 0; i < len(commandArgs); i++ {
		arg := commandArgs[i]
		if arg == "--per-page" || arg == "-p" {
			return true
		}
		if strings.HasPrefix(arg, "--per-page=") || strings.HasPrefix(arg, "-p=") {
			return true
		}
		// Supports short form like -p20.
		if strings.HasPrefix(arg, "-p") && len(arg) > 2 {
			return true
		}
	}
	return false
}

func pageFlagProvided(commandArgs []string) bool {
	for i := 0; i < len(commandArgs); i++ {
		arg := commandArgs[i]
		if arg == "--page" {
			return true
		}
		if strings.HasPrefix(arg, "--page=") {
			return true
		}
	}
	return false
}

func printFileList(fileList *[]files.File) error {
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 1, ' ', tabwriter.TabIndent)
	_, err := fmt.Fprintln(tw, aurora.Blue("File name\t File size\t Modified date"))
	if err != nil {
		return err
	}
	for _, file := range *fileList {
		_, err = fmt.Fprintln(
			tw,
			aurora.Blue(
				file.FileName+
					"\t "+strconv.FormatInt(file.Size, 10)+" bytes"+
					"\t "+file.ModifiedDate,
			),
		)
		if err != nil {
			return err
		}
	}

	if err = tw.Flush(); err != nil {
		return err
	}
	fmt.Println(aurora.Blue("Total files: " + strconv.Itoa(len(*fileList))))
	return nil
}

func listFilesInteractively(fileManager files.FileManager, inbox bool, startPage, perPage int) error {
	page := startPage
	displayed := 0
	seen := map[string]struct{}{}
	promptForNextPage := shouldPromptForNextPage()
	var reader *bufio.Reader
	if promptForNextPage {
		reader = bufio.NewReader(os.Stdin)
	}

	for {
		fileList, err := fileManager.ListFiles(inbox, page, perPage, false)
		if err != nil {
			return err
		}

		responsePageSize := len(*fileList)
		if responsePageSize == 0 {
			fmt.Println(aurora.Blue("Total files: " + strconv.Itoa(displayed)))
			return nil
		}

		newFiles := make([]files.File, 0, responsePageSize)
		for _, file := range *fileList {
			if _, exists := seen[file.FileName]; exists {
				continue
			}
			seen[file.FileName] = struct{}{}
			newFiles = append(newFiles, file)
		}
		if len(newFiles) == 0 {
			fmt.Println(aurora.White("No new files found in the next page. Stopping to avoid repeated pages."))
			fmt.Println(aurora.Blue("Total files: " + strconv.Itoa(displayed)))
			return nil
		}

		tw := tabwriter.NewWriter(os.Stdout, 0, 0, 1, ' ', tabwriter.TabIndent)
		_, err = fmt.Fprintln(tw, aurora.Blue("File name\t File size\t Modified date"))
		if err != nil {
			return err
		}
		for _, file := range newFiles {
			_, err = fmt.Fprintln(
				tw,
				aurora.Blue(
					file.FileName+
						"\t "+strconv.FormatInt(file.Size, 10)+" bytes"+
						"\t "+file.ModifiedDate,
				),
			)
			if err != nil {
				return err
			}
		}
		if err = tw.Flush(); err != nil {
			return err
		}

		displayed += len(newFiles)
		if responsePageSize < perPage {
			fmt.Println(aurora.White("Total files: " + strconv.Itoa(displayed)))
			return nil
		}

		if !promptForNextPage {
			page++
			continue
		}

		fmt.Println(aurora.White("Currently displayed files : " + strconv.Itoa(displayed)))
		fmt.Print(aurora.White("Press Enter to show next " + strconv.Itoa(perPage) + " files (q + Enter to stop): "))
		input, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		if strings.EqualFold(strings.TrimSpace(input), "q") {
			fmt.Println(aurora.White("Currently displayed files : " + strconv.Itoa(displayed)))
			return nil
		}
		page++
	}
}

func shouldPromptForNextPage() bool {
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}
